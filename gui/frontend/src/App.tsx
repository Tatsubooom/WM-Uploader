import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import './App.css'
import {
  AddToPlaylist, ClearCover, CreatePlaylist, DeletePlaylist, DiscardChanges, Download, GetLibrary, ListDevices, MovePlaylist,
  MoveTracks, ProbeFiles, RemoveTracks, RenamePlaylist, SetAlbumCover, SetCoverFromFile, SetGeneration, SetPlaylistTracks,
  TrackCover, Transfer,
} from '../wailsjs/go/main/App'
import { main } from '../wailsjs/go/models'
import { EventsOn, OnFileDrop, OnFileDropOff } from '../wailsjs/runtime/runtime'
import AlbumEditor, { DeviceAlbum } from './AlbumEditor'
import LibraryPane, { DEV_TRACK_MIME, albumKey, coverOrder, deviceAlbums } from './LibraryPane'
import GenPicker, { modelLabel, modelTitle } from './GenPicker'
import PlaylistPane, { PlaylistOps } from './PlaylistPane'
import QueuePane, { findDevAlbum, moveTrack, resolveTarget } from './QueuePane'
import SearchPane from './SearchPane'
import {
  DraggedVideo, IMAGE_EXT, Target, addToTarget, artistOver, limits, QAlbum, QTrack, albumCover, fmtBytes, fmtMs, groupIntoAlbums,
} from './util'

/** appended to messages about edits: they are written with the next transfer */
const LATER = '（「Walkman に転送」で書き込みます）'

type Progress = {
  itemId: string; index: number; total: number
  status: 'done' | 'error' | 'commit' | 'backup' | 'apply'; message: string; trackId: number
}

export default function App() {
  const [devices, setDevices] = useState<main.DeviceInfo[]>([])
  const [drive, setDrive] = useState('')
  const [lib, setLib] = useState<main.LibraryView | null>(null)
  const [covers, setCovers] = useState<Record<string, string>>({}) // album key -> cover
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [queue, setQueue] = useState<QAlbum[]>([])
  const [busy, setBusy] = useState('')
  const [progress, setProgress] = useState<{ done: number; total: number; label: string } | null>(null)
  const [toast, setToast] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [dragging, setDragging] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [editing, setEditing] = useState<DeviceAlbum | null>(null)
  const [tab, setTab] = useState<'queue' | 'search'>('queue')
  const [leftTab, setLeftTab] = useState<'albums' | 'playlists'>('albums')
  const [genOpen, setGenOpen] = useState(false)
  const [ask, setAsk] = useState<{ title: string; text: string; ok: string; run: () => void } | null>(null)
  const [showChanges, setShowChanges] = useState(false)
  // downloads started by dropping a search result on an album: result ID -> album
  const dlTargets = useRef(new Map<string, Target>())
  const editorDrop = useRef<((path: string) => void) | null>(null)
  const driveRef = useRef('')
  driveRef.current = drive

  const notify = useCallback((kind: 'ok' | 'error', text: string) => {
    setToast({ kind, text })
    window.setTimeout(() => setToast(t => (t?.text === text ? null : t)), kind === 'ok' ? 4000 : 9000)
  }, [])
  const onDownloaded = useCallback((items: main.QueueItem[], key: string) => {
    const t = dlTargets.current.get(key)
    dlTargets.current.delete(key)
    setQueue(q => (t ? addToTarget(q, items, t) : groupIntoAlbums(q, items)))
  }, [])
  const onSearchError = useCallback((msg: string) => notify('error', msg), [notify])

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
      if (!v.genError) {
        Object.assign(limits, { artistMax: v.profile.artistMaxCols, covers: v.profile.covers, aac: v.profile.aac })
      }
      setLib(v)
      setSelected(new Set())
      // album cover = the cover of its lowest-numbered track that has one
      const next: Record<string, string> = {}
      for (const a of limits.covers ? deviceAlbums(v, {}) : []) {
        for (const t of coverOrder(a.tracks)) {
          let url = ''
          try { url = await TrackCover(d, t.id) } catch { /* no cover */ }
          if (url) { next[albumKey(a)] = url; break }
        }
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
      const errs = items.filter(i => i.error)
      if (errs.length) notify('error', `${errs.length} 件を読み込めませんでした: ${errs[0].fileName || ''} ${errs[0].error}`)
      setQueue(q => groupIntoAlbums(q, items.filter(i => !i.error)))
    } finally {
      setBusy('')
    }
  }, [])

  // Window-level file drop: pictures on an album (queue) or on the editor become its cover,
  // everything else is added to the queue.
  useEffect(() => {
    OnFileDrop((x, y, paths) => {
      setDragging(false)
      const target = (document.elementFromPoint(x, y) as HTMLElement | null)?.closest('[data-cover-drop]') as HTMLElement | null
      const images = paths.filter(p => IMAGE_EXT.test(p))
      if (images.length === 1 && paths.length === 1) {
        const where = target?.dataset.coverDrop ?? (editorDrop.current ? 'editor' : '')
        if (where === 'editor' && editorDrop.current) { editorDrop.current(images[0]); return }
        if (where.startsWith('dev:')) {
          const id = Number(where.slice(4))
          SetAlbumCover(driveRef.current, id, images[0])
            .then(() => { notify('ok', 'ジャケットを変更しました' + LATER); return refreshLibrary(driveRef.current) })
            .catch(e => notify('error', String(e)))
          return
        }
        if (where.startsWith('album:')) {
          const gid = where.slice(6)
          SetCoverFromFile(where, images[0])
            .then(url => setQueue(q => q.map(a => (a.gid === gid ? { ...a, coverKey: where, coverUrl: url, crop: undefined } : a))))
            .catch(e => notify('error', String(e)))
          return
        }
        notify('error', '画像は、アルバムの画像の上にドロップしてください')
        return
      }
      const audio = paths.filter(p => !IMAGE_EXT.test(p))
      if (audio.length && !editorDrop.current) { setTab('queue'); addFiles(audio) }
    }, false)
    const isFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files')
    const over = (e: DragEvent) => { if (isFiles(e)) { e.preventDefault(); setDragging(true) } }
    const leave = (e: DragEvent) => { if (!e.relatedTarget) setDragging(false) }
    const drop = () => setDragging(false)
    window.addEventListener('dragover', over)
    window.addEventListener('dragleave', leave)
    window.addEventListener('drop', drop)
    return () => {
      OnFileDropOff()
      window.removeEventListener('dragover', over)
      window.removeEventListener('dragleave', leave)
      window.removeEventListener('drop', drop)
    }
  }, [addFiles, refreshLibrary])

  useEffect(() => EventsOn('transfer:progress', (p: Progress) => {
    if (p.status === 'backup' || p.status === 'commit' || p.status === 'apply') {
      setProgress(pr => ({ done: pr?.done ?? 0, total: p.total, label: p.message }))
      return
    }
    setProgress(pr => ({ done: (pr?.done ?? 0) + 1, total: p.total, label: `転送中 ${p.index + 1}/${p.total}` }))
    setQueue(q => q.map(a => ({
      ...a,
      tracks: a.tracks.map(t => (t.id === p.itemId
        ? { ...t, state: p.status === 'error' ? 'error' : 'done', stateMsg: p.message } as QTrack : t)),
    })))
  }), [])

  const removeTrack = (t: QTrack) => {
    ClearCover(t.id)
    setQueue(q => q.map(a => ({ ...a, tracks: a.tracks.filter(x => x.id !== t.id) })).filter(a => a.tracks.length > 0))
  }

  const libAlbums = useMemo(() => deviceAlbums(lib, covers), [lib, covers])
  const changes = lib?.changes ?? []
  const pendingAlbums = queue.map(a => ({ ...a, tracks: a.tracks.filter(t => t.state !== 'done') })).filter(a => a.tracks.length)
  const pendingCount = pendingAlbums.reduce((s, a) => s + a.tracks.length, 0)
  const pendingMs = pendingAlbums.reduce((s, a) => s + a.tracks.reduce((x, t) => x + t.durationMs, 0), 0)
  const pendingBytes = pendingAlbums.reduce((s, a) => s + a.tracks.reduce((x, t) => x + (t.estBytes || 0), 0), 0)
  const problems = pendingAlbums.filter(a => (!a.target && artistOver(a.artistWidth)) || a.tracks.some(t => !t.title.trim()))
  // queued tracks shown in the albums on the player they go into (key: the album's first track)
  const pendingInto = new Map<number, QTrack[]>()
  for (const a of pendingAlbums) {
    const d = findDevAlbum(libAlbums, a.target)
    if (d) pendingInto.set(d.tracks[0].id, [...(pendingInto.get(d.tracks[0].id) ?? []), ...a.tracks])
  }

  const doTransfer = async () => {
    if (!drive || (pendingCount === 0 && changes.length === 0)) return
    const items: main.TransferItem[] = []
    for (const a of pendingAlbums) {
      const tgt = resolveTarget(a, libAlbums)
      const cover = albumCover(a)
      const all = queue.find(q => q.gid === a.gid)!.tracks
      a.tracks.forEach((t, i) => items.push(main.TransferItem.createFrom({
        id: t.id, path: t.path, title: t.title, genre: t.genre,
        artist: tgt ? tgt.artist : a.artist, album: tgt ? tgt.album : a.name,
        trackNo: (tgt?.offset ?? 0) + (all.findIndex(x => x.id === t.id) + 1 || i + 1),
        // into an album on the player: its cover (when it has one)
        coverKey: tgt?.dev?.cover ? `dev:${tgt.dev.tracks[0].id}` : cover.key,
      })))
    }
    setBusy('転送中…')
    setProgress({ done: 0, total: items.length, label: '準備中…' })
    try {
      const msg = await Transfer(drive, items)
      notify('ok', `${msg}。抜くときは「ハードウェアの安全な取り外し」を使ってください。`)
      setShowChanges(false)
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
    try {
      await RemoveTracks(drive, [...selected])
      notify('ok', `${selected.size} 曲を削除しました${LATER}`)
      await refreshLibrary(drive)
    } catch (e) {
      notify('error', String(e))
    }
  }

  const moveTracks = async (ids: number[], target: DeviceAlbum) => {
    try {
      await MoveTracks(drive, ids, target.tracks[0].id)
      notify('ok', `${ids.length} 曲を「${target.album || 'Unknown Album'}」へ移動しました${LATER}`)
      await refreshLibrary(drive)
    } catch (e) {
      notify('error', String(e))
    }
  }

  // a queued track dropped on an album on the player: it will be added to that album
  const queueInto = (trackId: string, target: DeviceAlbum) => {
    setQueue(q => moveTrack(q, trackId, `dev:${target.tracks[0].id}`, -1, libAlbums))
    setTab('queue')
  }

  // a search result dropped on an album on the player: download it into that album
  const videoInto = async (v: DraggedVideo, target: DeviceAlbum) => {
    let split = true
    try { split = localStorage.getItem('wmu.split') !== '0' } catch { /* default */ }
    dlTargets.current.set(v.id, { id: target.tracks[0].id, album: target.album, artist: target.artist })
    try {
      await Download([main.DownloadRequest.createFrom({ key: v.id, url: v.url, album: '', split })])
      notify('ok', `「${v.title}」をダウンロードして「${target.album || 'Unknown Album'}」の転送待ちに入れます`)
    } catch (e) {
      dlTargets.current.delete(v.id)
      notify('error', String(e))
    }
  }

  // asks before an action that drops the edits not written yet
  const unlessChanges = (what: string, run: () => void) => {
    if (changes.length === 0) { run(); return }
    setAsk({
      title: `書き込んでいない変更が ${changes.length} 件あります`,
      text: `${what}と、まだ Walkman に書き込んでいない変更（削除・移動・編集・プレイリストなど）は取り消されます。`,
      ok: '変更を捨てて続ける', run,
    })
  }
  const discard = () => setAsk({
    title: `変更 ${changes.length} 件を取り消しますか？`,
    text: 'まだ Walkman に書き込んでいない変更を捨てて、Walkman の今の内容を読み込み直します。転送キューはそのまま残ります。',
    ok: '取り消す',
    run: async () => {
      try {
        await DiscardChanges(drive)
        setShowChanges(false)
        await refreshLibrary(drive)
        notify('ok', '変更を取り消しました')
      } catch (e) {
        notify('error', String(e))
      }
    },
  })

  // Applies a playlist edit (kept in the app until the transfer) and shows the result. Returns false on error.
  const playlistOp = async (f: () => Promise<void>, ok?: string) => {
    try {
      await f()
      if (ok) notify('ok', ok + LATER)
      const v = await GetLibrary(drive)
      setLib(v)
      return true
    } catch (e) {
      notify('error', String(e))
      return false
    }
  }
  const plOps: PlaylistOps = {
    create: (name, ids) => playlistOp(() => CreatePlaylist(drive, name, ids), `プレイリスト「${name.trim()}」を作りました`),
    rename: (i, name) => playlistOp(() => RenamePlaylist(drive, i, name)),
    remove: i => playlistOp(() => DeletePlaylist(drive, i), 'プレイリストを削除しました'),
    add: (i, ids) => playlistOp(() => AddToPlaylist(drive, i, ids),
      `「${lib?.playlists[i]?.name}」に追加しました（すでに入っている曲は飛ばします）`),
    setTracks: (i, ids) => playlistOp(() => SetPlaylistTracks(drive, i, ids)),
    move: (i, to) => playlistOp(() => MovePlaylist(drive, i, to)),
  }
  // album tab: "add the checked tracks to a playlist"
  const addSelectedTo = async (v: string) => {
    const ids = (lib?.tracks ?? []).filter(t => selected.has(t.id)).map(t => t.id) // library order
    if (!ids.length || v === '') return
    let ok: boolean
    if (v === 'new') {
      const names = new Set(lib?.playlists.map(p => p.name))
      let n = (lib?.playlists.length ?? 0) + 1
      while (names.has(`プレイリスト ${n}`)) n++
      ok = await plOps.create(`プレイリスト ${n}`, ids)
    } else {
      ok = await plOps.add(Number(v), ids)
    }
    if (ok) setSelected(new Set())
  }

  const pickGen = async (gen: number) => {
    setBusy('世代を設定中…')
    try {
      await SetGeneration(drive, gen)
      setGenOpen(false)
      await refreshLibrary(drive)
      if (queue.some(a => a.tracks.some(t => t.state !== 'done'))) {
        notify('ok', '世代を変えました。キューにある曲の変換方法は、転送するときに新しい世代に合わせて決まります')
      }
    } catch (e) {
      notify('error', String(e))
    } finally {
      setBusy('')
    }
  }

  const dev = devices.find(d => d.drive === drive)
  const usedRatio = dev && dev.totalBytes > 0 ? 1 - dev.freeBytes / dev.totalBytes : 0
  const freeAfter = dev ? dev.freeBytes - pendingBytes : 0
  const tooBig = !!dev && pendingCount > 0 && freeAfter < 0

  return (
    <div className="app">
      <header className="top">
        <div className="brand">WM-Uploader</div>
        <div className="device">
          {devices.length === 0 ? (
            <span className="muted">Walkman が接続されていません</span>
          ) : (
            <>
              <select value={drive} disabled={!!busy} onChange={e => { const v = e.target.value; unlessChanges('別の Walkman に切り替える', () => setDrive(v)) }}>
                {devices.map(d => <option key={d.drive} value={d.drive}>{d.drive} {d.label || 'WALKMAN'}</option>)}
              </select>
              {dev && (
                <div className="capacity" title={`空き ${fmtBytes(dev.freeBytes)} / ${fmtBytes(dev.totalBytes)}`}>
                  <div className="bar"><div style={{ width: `${(usedRatio * 100).toFixed(1)}%` }} /></div>
                  <span className="muted">空き {fmtBytes(dev.freeBytes)}</span>
                </div>
              )}
              {lib && (
                <button className={`model-chip ${lib.genError ? 'warn' : ''}`} title={modelTitle(lib.identity)}
                  disabled={!!busy} onClick={() => setGenOpen(true)}>
                  {modelLabel(lib.identity)}
                  {!lib.genError && lib.profile.gen < 7 && <span className="muted"> ・MP3 のみ・ジャケットなし</span>}
                </button>
              )}
              {lib && !lib.genError && <span className="muted">{libAlbums.length} アルバム・{lib.tracks.length} 曲・{fmtMs(lib.totalMs)}</span>}
            </>
          )}
        </div>
        <button className="ghost" onClick={() => { refreshDevices(); refreshLibrary(drive) }} disabled={!!busy}>更新</button>
      </header>

      <main className="panes">
        <section className="pane">
          <div className="pane-head">
            <div className="tabs">
              <button className={leftTab === 'albums' ? 'on' : ''} onClick={() => setLeftTab('albums')}>アルバム</button>
              <button className={leftTab === 'playlists' ? 'on' : ''} onClick={() => setLeftTab('playlists')}
                title="曲をここへドラッグするとプレイリストの一覧に切り替わります"
                onDragOver={e => { if (e.dataTransfer.types.includes(DEV_TRACK_MIME)) setLeftTab('playlists') }}>
                プレイリスト{lib && lib.playlists.length > 0 && <span className="tab-count">{lib.playlists.length}</span>}
              </button>
            </div>
            <div className="spacer" />
            {changes.length > 0 && (
              <button className="changes-chip" onClick={() => setShowChanges(v => !v)} title="まだ Walkman に書き込んでいない変更">
                未反映の変更 {changes.length} 件 {showChanges ? '▴' : '▾'}
              </button>
            )}
            {leftTab === 'albums' && selected.size > 0 && (
              <>
                <select className="pl-add" value="" disabled={!!busy} onChange={e => addSelectedTo(e.target.value)}>
                  <option value="">{selected.size} 曲をプレイリストに追加…</option>
                  {lib?.playlists.map(p => <option key={p.index} value={p.index}>{p.name}</option>)}
                  <option value="new">＋ 新しいプレイリスト</option>
                </select>
                <button className="danger" onClick={() => setConfirmDelete(true)} disabled={!!busy}>{selected.size} 曲を削除</button>
              </>
            )}
          </div>
          {showChanges && changes.length > 0 && (
            <div className="changes">
              <ol>{changes.map((c, i) => <li key={i}>{c}</li>)}</ol>
              <div className="row">
                <span className="muted small">「Walkman に転送」を押すと、バックアップを取ってからまとめて書き込みます。</span>
                <div className="spacer" />
                <button className="small-btn danger" disabled={!!busy} onClick={discard}>すべて取り消す</button>
              </div>
            </div>
          )}
          {lib?.genError ? (
            <GenPicker lib={lib} onPick={pickGen} busy={!!busy} />
          ) : leftTab === 'albums' ? (
            <LibraryPane lib={lib} albums={libAlbums} selected={selected} setSelected={setSelected}
              onEdit={setEditing} onMove={moveTracks} pending={pendingInto} onQueueDrop={queueInto} onVideoDrop={videoInto}
              busy={!!busy} />
          ) : (
            <PlaylistPane lib={lib} ops={plOps} busy={!!busy} />
          )}
        </section>

        <section className={`pane queue ${dragging ? 'drag' : ''}`}>
          <div className="pane-head">
            <div className="tabs">
              <button className={tab === 'queue' ? 'on' : ''} onClick={() => setTab('queue')}>
                転送キュー{pendingCount > 0 && <span className="tab-count">{pendingCount}</span>}
              </button>
              <button className={tab === 'search' ? 'on' : ''} onClick={() => setTab('search')}>検索・ダウンロード</button>
            </div>
            {tab === 'queue' && <span className="muted">{pendingAlbums.length} アルバム・{pendingCount} 曲・{fmtMs(pendingMs)}</span>}
            <div className="spacer" />
            {tab === 'queue' && queue.length > 0 && (
              <button className="ghost" disabled={!!busy}
                onClick={() => { queue.forEach(a => { ClearCover(`album:${a.gid}`); a.tracks.forEach(t => ClearCover(t.id)) }); setQueue([]) }}>
                クリア
              </button>
            )}
          </div>
          {tab === 'queue' && (
            <QueuePane albums={queue} setAlbums={setQueue} devAlbums={libAlbums} busy={!!busy} dragging={dragging} onRemoveTrack={removeTrack}
              onError={msg => notify('error', msg)} />
          )}
          <SearchPane hidden={tab !== 'search'} onDownloaded={onDownloaded} onError={onSearchError} />
          <div className="footer">
            {progress ? (
              <div className="progress">
                <div className="bar"><div style={{ width: `${progress.total ? (progress.done / progress.total) * 100 : 0}%` }} /></div>
                <span className="muted">{progress.label}</span>
              </div>
            ) : (
              <span className={problems.length ? 'err' : 'muted'}>
                {problems.length > 0 ? `アーティスト名が長すぎるか、タイトルが空のアルバムが ${problems.length} 件あります` : busy}
              </span>
            )}
            <div className="spacer" />
            {dev && pendingCount > 0 && !progress && (
              <span className={`est ${tooBig ? 'err' : 'muted'}`}
                title="変換後のサイズの見積もりです（ジャケットとファイルシステムの余白を含む）">
                約 {fmtBytes(pendingBytes)}・{tooBig ? `${fmtBytes(-freeAfter)} 足りません` : `転送後の空き ${fmtBytes(freeAfter)}`}
              </span>
            )}
            <button className="primary" onClick={doTransfer}
              title="バックアップを取ってから、転送キューの曲と未反映の変更をまとめて書き込みます"
              disabled={!drive || !lib || !!lib.genError || (pendingCount === 0 && changes.length === 0) || problems.length > 0 || tooBig || !!busy}>
              Walkman に転送（{[pendingCount > 0 || changes.length === 0 ? `${pendingCount} 曲` : '', changes.length > 0 ? `変更 ${changes.length} 件` : ''].filter(Boolean).join('・')}）
            </button>
          </div>
          {dragging && <div className="drop-overlay">ドロップしてキューに追加</div>}
        </section>
      </main>

      {genOpen && lib && <GenPicker lib={lib} onPick={g => unlessChanges('世代を変える', () => pickGen(g))} onClose={() => setGenOpen(false)} busy={!!busy} />}
      {editing && (
        <AlbumEditor drive={drive} album={editing}
          registerCoverDrop={f => { editorDrop.current = f }}
          onError={msg => notify('error', msg)}
          onClose={(changed, msg) => {
            setEditing(null)
            if (msg) notify('ok', msg)
            if (changed) refreshLibrary(drive)
          }} />
      )}
      {confirmDelete && (
        <div className="modal-bg" onClick={() => setConfirmDelete(false)}>
          <div className="modal" onClick={e => e.stopPropagation()}>
            <h3>{selected.size} 曲を Walkman から削除しますか？</h3>
            <p className="muted">「Walkman に転送」を押したときに削除します。それまでは「未反映の変更」から取り消せます。書き込む前に自動でバックアップを取ります。</p>
            <div className="modal-actions">
              <div className="spacer" />
              <button className="ghost" onClick={() => setConfirmDelete(false)}>キャンセル</button>
              <button className="danger" onClick={doDelete}>削除する</button>
            </div>
          </div>
        </div>
      )}
      {ask && (
        <div className="modal-bg" onClick={() => setAsk(null)}>
          <div className="modal" onClick={e => e.stopPropagation()}>
            <h3>{ask.title}</h3>
            <p className="muted">{ask.text}</p>
            <div className="modal-actions">
              <div className="spacer" />
              <button className="ghost" onClick={() => setAsk(null)}>キャンセル</button>
              <button className="danger" onClick={() => { const r = ask.run; setAsk(null); r() }}>{ask.ok}</button>
            </div>
          </div>
        </div>
      )}
      {toast && <div className={`toast ${toast.kind}`} onClick={() => setToast(null)}>{toast.text}</div>}
    </div>
  )
}
