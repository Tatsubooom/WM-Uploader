import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import './App.css'
import {
  ArtistWidth, ChooseCover, ClearCover, GetLibrary, ListDevices, ProbeFiles,
  RemoveTracks, SetCoverFromFile, TrackCover, Transfer,
} from '../wailsjs/go/main/App'
import { core, main } from '../wailsjs/go/models'
import { EventsOn, OnFileDrop, OnFileDropOff } from '../wailsjs/runtime/runtime'

const ARTIST_MAX = 12
const IMAGE_EXT = /\.(jpe?g|png|webp)$/i

type Progress = {
  itemId: string; index: number; total: number
  status: 'done' | 'error' | 'commit' | 'backup'; message: string; trackId: number
}

type Item = main.QueueItem & { width: number; state?: 'done' | 'error'; stateMsg?: string }

function fmtMs(ms: number) {
  const s = Math.round(ms / 1000)
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}` : `${m}:${String(sec).padStart(2, '0')}`
}

function fmtBytes(n: number) {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GB`
  return `${(n / (1 << 20)).toFixed(0)} MB`
}

function convertLabel(it: main.QueueItem) {
  if (!it.convert) return 'そのまま転送'
  if (it.codec !== 'mp3') return `${it.codec.toUpperCase()} → MP3`
  return `${(it.sampleRate / 1000).toFixed(1)}kHz → 44.1kHz`
}

export default function App() {
  const [devices, setDevices] = useState<main.DeviceInfo[]>([])
  const [drive, setDrive] = useState('')
  const [lib, setLib] = useState<main.LibraryView | null>(null)
  const [covers, setCovers] = useState<Record<number, string>>({})
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [queue, setQueue] = useState<Item[]>([])
  const [busy, setBusy] = useState<string>('')
  const [progress, setProgress] = useState<{ done: number; total: number; label: string } | null>(null)
  const [toast, setToast] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [dragging, setDragging] = useState(false)
  const [bulkArtist, setBulkArtist] = useState('')
  const [bulkArtistWidth, setBulkArtistWidth] = useState(0)
  const [bulkAlbum, setBulkAlbum] = useState('')
  const [confirmDelete, setConfirmDelete] = useState(false)
  const driveRef = useRef('')
  driveRef.current = drive

  const notify = (kind: 'ok' | 'error', text: string) => {
    setToast({ kind, text })
    window.setTimeout(() => setToast(t => (t?.text === text ? null : t)), kind === 'ok' ? 4000 : 9000)
  }

  const refreshDevices = useCallback(async () => {
    try {
      const ds = await ListDevices()
      setDevices(ds)
      setDrive(d => (ds.some(x => x.drive === d) ? d : ds[0]?.drive ?? ''))
      if (ds.length === 0) setLib(null)
    } catch (e) {
      notify('error', String(e))
    }
  }, [])

  const refreshLibrary = useCallback(async (d: string) => {
    if (!d) return
    try {
      const v = await GetLibrary(d)
      setLib(v)
      setSelected(new Set())
      // load one cover per album
      const seen = new Set<string>()
      const want: core.TrackInfo[] = []
      for (const t of v.tracks) {
        const k = `${t.artist}\u0000${t.album}`
        if (!seen.has(k)) { seen.add(k); want.push(t) }
      }
      const next: Record<number, string> = {}
      for (const t of want) {
        try { next[t.id] = await TrackCover(d, t.id) } catch { /* no cover */ }
      }
      setCovers(next)
    } catch (e) {
      setLib(null)
      notify('error', String(e))
    }
  }, [])

  useEffect(() => { refreshDevices() }, [refreshDevices])
  useEffect(() => { refreshLibrary(drive) }, [drive, refreshLibrary])
  useEffect(() => {
    const t = window.setInterval(refreshDevices, 4000)
    return () => window.clearInterval(t)
  }, [refreshDevices])

  const addFiles = useCallback(async (paths: string[]) => {
    setBusy('ファイルを解析中…')
    try {
      const items = await ProbeFiles(paths)
      const withWidth: Item[] = items.map(it => ({ ...it, artist: '', width: 0 } as Item))
      const errs = withWidth.filter(i => i.error)
      if (errs.length) notify('error', `${errs.length} 件を読み込めませんでした: ${errs[0].fileName || ''} ${errs[0].error}`)
      setQueue(q => [...q, ...withWidth.filter(i => !i.error)])
    } finally {
      setBusy('')
    }
  }, [])

  // window-wide drop: audio files/folders -> queue; an image dropped on a queue card -> its cover
  useEffect(() => {
    OnFileDrop((x, y, paths) => {
      setDragging(false)
      const card = (document.elementFromPoint(x, y) as HTMLElement | null)?.closest('[data-item-id]') as HTMLElement | null
      const images = paths.filter(p => IMAGE_EXT.test(p))
      if (card && images.length === 1 && paths.length === 1) {
        const id = card.dataset.itemId!
        SetCoverFromFile(id, images[0])
          .then(url => setQueue(q => q.map(i => (i.id === id ? { ...i, cover: url } as Item : i))))
          .catch(e => notify('error', String(e)))
        return
      }
      const audio = paths.filter(p => !IMAGE_EXT.test(p))
      if (audio.length) addFiles(audio)
      else if (images.length) notify('error', '画像はキューの曲の上にドロップすると、その曲のジャケットになります')
    }, false)
    const over = (e: DragEvent) => { e.preventDefault(); setDragging(true) }
    const leave = (e: DragEvent) => { if (!e.relatedTarget) setDragging(false) }
    window.addEventListener('dragover', over)
    window.addEventListener('dragleave', leave)
    window.addEventListener('drop', () => setDragging(false))
    return () => {
      OnFileDropOff()
      window.removeEventListener('dragover', over)
      window.removeEventListener('dragleave', leave)
    }
  }, [addFiles])

  useEffect(() => {
    return EventsOn('transfer:progress', (p: Progress) => {
      if (p.status === 'backup' || p.status === 'commit') {
        setProgress(pr => ({ done: pr?.done ?? 0, total: p.total, label: p.message }))
        return
      }
      setProgress(pr => ({ done: (pr?.done ?? 0) + 1, total: p.total, label: `転送中 ${p.index + 1}/${p.total}` }))
      setQueue(q => q.map(i => (i.id === p.itemId ? { ...i, state: p.status === 'error' ? 'error' : 'done', stateMsg: p.message } as Item : i)))
    })
  }, [])

  const updateItem = (id: string, patch: Partial<Item>) =>
    setQueue(q => q.map(i => (i.id === id ? { ...i, ...patch } as Item : i)))

  const setArtist = async (id: string, artist: string) => {
    updateItem(id, { artist })
    const w = await ArtistWidth(artist)
    updateItem(id, { width: w })
  }

  const applyBulk = async () => {
    const w = await ArtistWidth(bulkArtist)
    setQueue(q => q.map(i => ({
      ...i,
      ...(bulkArtist.trim() !== '' ? { artist: bulkArtist, width: w } : {}),
      ...(bulkAlbum.trim() !== '' ? { album: bulkAlbum } : {}),
    } as Item)))
  }

  const removeItem = (id: string) => {
    ClearCover(id)
    setQueue(q => q.filter(i => i.id !== id))
  }

  const pending = queue.filter(i => i.state !== 'done')
  const invalid = pending.filter(i => i.width > ARTIST_MAX || i.title.trim() === '')
  const queueMs = pending.reduce((s, i) => s + i.durationMs, 0)

  const doTransfer = async () => {
    if (!drive || pending.length === 0) return
    setBusy('転送中…')
    setProgress({ done: 0, total: pending.length, label: '準備中…' })
    try {
      const msg = await Transfer(drive, pending.map(i => main.TransferItem.createFrom({
        id: i.id, path: i.path, title: i.title, artist: i.artist, album: i.album, genre: i.genre,
      })))
      notify('ok', `${msg}。抜くときは「ハードウェアの安全な取り外し」を使ってください。`)
      await refreshLibrary(drive)
    } catch (e) {
      notify('error', String(e))
    } finally {
      setBusy('')
      setProgress(null)
    }
  }

  const doDelete = async () => {
    setConfirmDelete(false)
    setBusy('削除中…')
    try {
      await RemoveTracks(drive, [...selected])
      notify('ok', `${selected.size} 曲を削除しました`)
      await refreshLibrary(drive)
    } catch (e) {
      notify('error', String(e))
    } finally {
      setBusy('')
    }
  }

  const groups = useMemo(() => {
    const out: { artist: string; album: string; tracks: core.TrackInfo[] }[] = []
    for (const t of lib?.tracks ?? []) {
      const last = out[out.length - 1]
      if (last && last.artist === t.artist && last.album === t.album) last.tracks.push(t)
      else out.push({ artist: t.artist, album: t.album, tracks: [t] })
    }
    return out
  }, [lib])

  const dev = devices.find(d => d.drive === drive)
  const usedRatio = dev && dev.totalBytes > 0 ? 1 - dev.freeBytes / dev.totalBytes : 0

  return (
    <div className="app">
      <header className="top">
        <div className="brand">WM-Uploader</div>
        <div className="device">
          {devices.length === 0 ? (
            <span className="muted">Walkman が接続されていません</span>
          ) : (
            <>
              <select value={drive} onChange={e => setDrive(e.target.value)}>
                {devices.map(d => <option key={d.drive} value={d.drive}>{d.drive} {d.label || 'WALKMAN'}</option>)}
              </select>
              {dev && (
                <div className="capacity" title={`空き ${fmtBytes(dev.freeBytes)} / ${fmtBytes(dev.totalBytes)}`}>
                  <div className="bar"><div style={{ width: `${(usedRatio * 100).toFixed(1)}%` }} /></div>
                  <span className="muted">空き {fmtBytes(dev.freeBytes)}</span>
                </div>
              )}
              {lib && <span className="muted">{lib.tracks.length} 曲・{fmtMs(lib.totalMs)}</span>}
            </>
          )}
        </div>
        <button className="ghost" onClick={() => { refreshDevices(); refreshLibrary(drive) }} disabled={!!busy}>更新</button>
      </header>

      <main className="panes">
        <section className="pane">
          <div className="pane-head">
            <h2>Walkman の曲</h2>
            <div className="spacer" />
            {selected.size > 0 && (
              <button className="danger" onClick={() => setConfirmDelete(true)} disabled={!!busy}>
                {selected.size} 曲を削除
              </button>
            )}
          </div>
          <div className="scroll">
            {!lib && <div className="empty">Walkman をつなぐと、ここに曲が表示されます</div>}
            {lib && lib.tracks.length === 0 && <div className="empty">曲は入っていません</div>}
            {groups.map(g => (
              <div className="album" key={`${g.artist}/${g.album}/${g.tracks[0].id}`}>
                <div className="album-head">
                  {covers[g.tracks[0].id]
                    ? <img src={covers[g.tracks[0].id]} alt="" />
                    : <div className="noimg">♪</div>}
                  <div className="album-meta">
                    <div className="album-title">{g.album || 'Unknown Album'}</div>
                    <div className="muted">{g.artist}</div>
                  </div>
                  <input
                    type="checkbox"
                    title="アルバムの曲をすべて選択"
                    checked={g.tracks.every(t => selected.has(t.id))}
                    onChange={e => setSelected(s => {
                      const n = new Set(s)
                      g.tracks.forEach(t => (e.target.checked ? n.add(t.id) : n.delete(t.id)))
                      return n
                    })}
                  />
                </div>
                {g.tracks.map(t => (
                  <label className="track" key={t.id}>
                    <input
                      type="checkbox"
                      checked={selected.has(t.id)}
                      onChange={e => setSelected(s => {
                        const n = new Set(s)
                        e.target.checked ? n.add(t.id) : n.delete(t.id)
                        return n
                      })}
                    />
                    <span className="no">{t.trackNo > 0 ? t.trackNo : ''}</span>
                    <span className="title">{t.title}</span>
                    <span className="muted len">{fmtMs(t.lengthMs)}</span>
                  </label>
                ))}
              </div>
            ))}
          </div>
        </section>

        <section className={`pane queue ${dragging ? 'drag' : ''}`}>
          <div className="pane-head">
            <h2>転送キュー</h2>
            <span className="muted">{pending.length} 曲・{fmtMs(queueMs)}</span>
            <div className="spacer" />
            {queue.length > 0 && <button className="ghost" onClick={() => { queue.forEach(i => ClearCover(i.id)); setQueue([]) }} disabled={!!busy}>クリア</button>}
          </div>

          {queue.length > 0 && (
            <div className="bulk">
              <input placeholder="アーティスト（全曲）" value={bulkArtist}
                onChange={async e => { setBulkArtist(e.target.value); setBulkArtistWidth(await ArtistWidth(e.target.value)) }} />
              <span className={`count ${bulkArtistWidth > ARTIST_MAX ? 'over' : ''}`}>{bulkArtistWidth}/{ARTIST_MAX}</span>
              <input placeholder="アルバム（全曲）" value={bulkAlbum} onChange={e => setBulkAlbum(e.target.value)} />
              <button onClick={applyBulk} disabled={bulkArtistWidth > ARTIST_MAX || (!bulkArtist.trim() && !bulkAlbum.trim())}>全曲に適用</button>
            </div>
          )}

          <div className="scroll">
            {queue.length === 0 && (
              <div className="dropzone">
                <div className="big">ここに曲やフォルダをドロップ</div>
                <div className="muted">MP3 / M4A / Opus / FLAC / WAV など。44.1kHz の MP3 以外は MP3 320kbps に変換して転送します。</div>
                <div className="muted">ジャケットは曲に埋め込まれた画像・同名の画像・cover.jpg を自動で使います。画像を曲の上にドロップすると差し替えられます。</div>
              </div>
            )}
            {queue.map(it => (
              <div className={`item ${it.state ?? ''}`} key={it.id} data-item-id={it.id}>
                <button className="cover" title="クリックでジャケットを選択（画像をドロップしても変更できます）"
                  onClick={async () => { const u = await ChooseCover(it.id); if (u) updateItem(it.id, { cover: u }) }}>
                  {it.cover ? <img src={it.cover} alt="" /> : <span>画像なし</span>}
                </button>
                <div className="fields">
                  <input className="title-in" value={it.title} placeholder="タイトル" onChange={e => updateItem(it.id, { title: e.target.value })} />
                  <div className="row">
                    <input value={it.artist} placeholder="アーティスト（空欄は Unknown）" onChange={e => setArtist(it.id, e.target.value)} />
                    <span className={`count ${it.width > ARTIST_MAX ? 'over' : ''}`}>{it.width}/{ARTIST_MAX}</span>
                    <input value={it.album} placeholder="アルバム" onChange={e => updateItem(it.id, { album: e.target.value })} />
                  </div>
                  <div className="row meta">
                    <span className={`badge ${it.convert ? 'conv' : 'pass'}`}>{convertLabel(it)}</span>
                    <span className="muted">{fmtMs(it.durationMs)}</span>
                    <span className="muted file" title={it.path}>{it.fileName}</span>
                    {it.state === 'done' && <span className="ok">転送済み</span>}
                    {it.state === 'error' && <span className="err" title={it.stateMsg}>失敗: {it.stateMsg}</span>}
                  </div>
                </div>
                <div className="item-actions">
                  {it.cover && <button className="link" onClick={() => { ClearCover(it.id); updateItem(it.id, { cover: '' }) }}>画像を外す</button>}
                  <button className="link" onClick={() => removeItem(it.id)} disabled={!!busy}>キューから外す</button>
                </div>
              </div>
            ))}
          </div>

          <div className="footer">
            {progress ? (
              <div className="progress">
                <div className="bar"><div style={{ width: `${progress.total ? (progress.done / progress.total) * 100 : 0}%` }} /></div>
                <span className="muted">{progress.label}</span>
              </div>
            ) : (
              <span className="muted">
                {invalid.length > 0 ? `アーティスト名が長すぎるか、タイトルが空の曲が ${invalid.length} 件あります` : busy}
              </span>
            )}
            <div className="spacer" />
            <button className="primary" onClick={doTransfer}
              disabled={!drive || pending.length === 0 || invalid.length > 0 || !!busy}>
              Walkman に転送（{pending.length} 曲）
            </button>
          </div>
          {dragging && <div className="drop-overlay">ドロップしてキューに追加</div>}
        </section>
      </main>

      {confirmDelete && (
        <div className="modal-bg" onClick={() => setConfirmDelete(false)}>
          <div className="modal" onClick={e => e.stopPropagation()}>
            <h3>{selected.size} 曲を Walkman から削除しますか？</h3>
            <p className="muted">削除の前に自動でバックアップを取ります。</p>
            <div className="modal-actions">
              <button className="ghost" onClick={() => setConfirmDelete(false)}>キャンセル</button>
              <button className="danger" onClick={doDelete}>削除する</button>
            </div>
          </div>
        </div>
      )}
      {toast && <div className={`toast ${toast.kind}`} onClick={() => setToast(null)}>{toast.text}</div>}
    </div>
  )
}
