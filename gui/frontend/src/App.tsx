import { useCallback, useEffect, useRef, useState } from 'react'
import './App.css'
import {
  ClearCover, CreatePlaylist, DeletePlaylist, DiscardChanges, Download, GetLibrary, ListDevices, MoveBetweenPlaylists,
  MovePlaylist, ProbeFiles, RemoveTracks, RenamePlaylist, SetCoverFromFile, SetGeneration, SetPlaylistTracks, SetSongCover,
  SplitAlbums, TrackCovers, Transfer,
} from '../wailsjs/go/main/App'
import { core, main } from '../wailsjs/go/models'
import { EventsOn, OnFileDrop, OnFileDropOff } from '../wailsjs/runtime/runtime'
import GenPicker, { modelLabel, modelTitle } from './GenPicker'
import QueuePane from './QueuePane'
import SearchPane from './SearchPane'
import SongEditor from './SongEditor'
import WalkmanPane, { PlaylistOps } from './WalkmanPane'
import {
  DraggedVideo, IMAGE_EXT, NAME_MAX, QGroup, QTrack, addToPlaylistGroup, artistOver, fmtBytes, fmtMs, groupIntoGroups, limits,
  moveQTrack, trackCover,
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
  const [covers, setCovers] = useState<Record<number, string>>({}) // song ID -> cover
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [queue, setQueue] = useState<QGroup[]>([])
  const [busy, setBusy] = useState('')
  const [progress, setProgress] = useState<{ done: number; total: number; label: string } | null>(null)
  const [toast, setToast] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [dragging, setDragging] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [editing, setEditing] = useState<core.TrackInfo | null>(null)
  const [tab, setTab] = useState<'queue' | 'search'>('queue')
  const [genOpen, setGenOpen] = useState(false)
  const [ask, setAsk] = useState<{ title: string; text: string; ok: string; run: () => void } | null>(null)
  const [showChanges, setShowChanges] = useState(false)
  // downloads started by dropping a search result on a playlist: result ID -> playlist
  const dlTargets = useRef(new Map<string, { uid: number; name: string }>())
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
    setQueue(q => (t ? addToPlaylistGroup(q, items, t.uid, t.name) : groupIntoGroups(q, items)))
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

  /**
   * Reads the library view (with the edits not written yet). coverIds: the songs whose covers to
   * load again ("all" after opening a player or a transfer; none for playlist edits).
   */
  const refreshLibrary = useCallback(async (d: string, coverIds: number[] | 'all' = 'all') => {
    if (!d) return
    try {
      const v = await GetLibrary(d)
      if (!v.genError) {
        Object.assign(limits, { artistMax: v.profile.artistMaxCols, covers: v.profile.covers, aac: v.profile.aac })
      }
      setLib(v)
      const live = new Set(v.tracks.map(t => t.id))
      setSelected(s => new Set([...s].filter(id => live.has(id))))
      const ids = coverIds === 'all' ? v.tracks.map(t => t.id) : coverIds
      if (!limits.covers || v.genError) { setCovers({}); return }
      if (ids.length === 0) return
      const got = await TrackCovers(d, ids)
      setCovers(c => {
        const n: Record<number, string> = coverIds === 'all' ? {} : { ...c }
        for (const id of ids) {
          if (got[id]) n[id] = got[id]
          else delete n[id]
        }
        return n
      })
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
      setQueue(q => groupIntoGroups(q, items.filter(i => !i.error)))
    } finally {
      setBusy('')
    }
  }, [])

  // Window-level file drop: a picture on a song (player or queue), a queue group or the editor
  // becomes its cover; everything else is added to the queue.
  useEffect(() => {
    OnFileDrop((x, y, paths) => {
      setDragging(false)
      const target = (document.elementFromPoint(x, y) as HTMLElement | null)?.closest('[data-cover-drop]') as HTMLElement | null
      const images = paths.filter(p => IMAGE_EXT.test(p))
      if (images.length === 1 && paths.length === 1) {
        const where = target?.dataset.coverDrop ?? (editorDrop.current ? 'editor' : '')
        if (where === 'editor' && editorDrop.current) { editorDrop.current(images[0]); return }
        if (where.startsWith('song:')) {
          const id = Number(where.slice(5))
          SetSongCover(driveRef.current, id, images[0])
            .then(() => { notify('ok', 'ジャケットを変更しました' + LATER); return refreshLibrary(driveRef.current, [id]) })
            .catch(e => notify('error', String(e)))
          return
        }
        if (where.startsWith('q:')) {
          const id = where.slice(2)
          SetCoverFromFile(`cover:${id}`, images[0])
            .then(url => setQueue(q => q.map(g => ({
              ...g, tracks: g.tracks.map(t => (t.id === id ? { ...t, coverKey: `cover:${id}`, coverUrl: url, crop: undefined } as QTrack : t)),
            }))))
            .catch(e => notify('error', String(e)))
          return
        }
        if (where.startsWith('grp:')) {
          const gid = where.slice(4)
          SetCoverFromFile(where, images[0])
            .then(url => setQueue(q => q.map(g => (g.gid !== gid ? g : {
              ...g, tracks: g.tracks.map(t => ({ ...t, coverKey: where, coverUrl: url, crop: undefined } as QTrack)),
            }))))
            .catch(e => notify('error', String(e)))
          return
        }
        notify('error', '画像は、曲のジャケットの上にドロップしてください')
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
    setQueue(q => q.map(g => ({
      ...g,
      tracks: g.tracks.map(t => (t.id === p.itemId
        ? { ...t, state: p.status === 'error' ? 'error' : 'done', stateMsg: p.message } as QTrack : t)),
    })))
  }), [])

  const removeTrack = (t: QTrack) => {
    ClearCover(t.id)
    if (t.coverKey?.startsWith('cover:')) ClearCover(t.coverKey)
    setQueue(q => q.map(g => ({ ...g, tracks: g.tracks.filter(x => x.id !== t.id) })).filter(g => g.tracks.length > 0))
  }

  const playlists = lib?.playlists ?? []
  const changes = lib?.changes ?? []
  const pendingGroups = queue.map(g => ({ ...g, tracks: g.tracks.filter(t => t.state !== 'done') })).filter(g => g.tracks.length)
  const pendingCount = pendingGroups.reduce((s, g) => s + g.tracks.length, 0)
  const pendingMs = pendingGroups.reduce((s, g) => s + g.tracks.reduce((x, t) => x + t.durationMs, 0), 0)
  const pendingBytes = pendingGroups.reduce((s, g) => s + g.tracks.reduce((x, t) => x + (t.estBytes || 0), 0), 0)
  const badSongs = pendingGroups.flatMap(g => g.tracks).filter(t => artistOver(t.artistWidth) || !t.title.trim()).length
  const badGroups = pendingGroups.filter(g => g.dest === 'new' && (!g.name.trim() || g.name.trim().length > NAME_MAX)
    || (g.dest === 'pl' && !playlists.some(p => p.uid === g.uid))).length
  const problem = badSongs > 0 ? `アーティスト名が長すぎるか、曲名が空の曲が ${badSongs} 曲あります`
    : badGroups > 0 ? `プレイリスト名が空・長すぎる、または追加先のプレイリストがないものが ${badGroups} 件あります` : ''
  // queued songs shown in the playlists on the player they go into
  const pendingInto = new Map<number, QTrack[]>()
  for (const g of pendingGroups) if (g.dest === 'pl') pendingInto.set(g.uid, [...(pendingInto.get(g.uid) ?? []), ...g.tracks])

  const doTransfer = async () => {
    if (!drive || (pendingCount === 0 && changes.length === 0)) return
    const items: main.TransferItem[] = []
    for (const g of pendingGroups) {
      for (const t of g.tracks) {
        items.push(main.TransferItem.createFrom({
          id: t.id, path: t.path, title: t.title, artist: t.artist, genre: t.genre, coverKey: trackCover(t).key,
          group: g.gid, playlistUid: g.dest === 'pl' ? g.uid : 0, playlistName: g.dest === 'new' ? g.name.trim() : '',
        }))
      }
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

  // Applies an edit of the player (kept in the app until the transfer) and shows the result.
  // Returns false on error.
  const edit = async (f: () => Promise<void>, ok?: string, coverIds: number[] = []) => {
    try {
      await f()
      if (ok) notify('ok', ok + LATER)
      await refreshLibrary(drive, coverIds)
      return true
    } catch (e) {
      notify('error', String(e))
      return false
    }
  }
  const plName = (i: number) => playlists[i]?.name ?? ''
  const plOps: PlaylistOps = {
    create: (name, ids) => edit(() => CreatePlaylist(drive, name, ids), `プレイリスト「${name.trim()}」を作りました`),
    rename: (i, name) => edit(() => RenamePlaylist(drive, i, name)),
    remove: i => edit(() => DeletePlaylist(drive, i), 'プレイリストを削除しました'),
    moveSongs: (from, to, ids, at) => edit(() => MoveBetweenPlaylists(drive, from, to, ids, at),
      from === to ? undefined : from >= 0 ? `${ids.length} 曲を「${plName(to)}」へ移しました` : `「${plName(to)}」に ${ids.length} 曲を追加しました`),
    setTracks: (i, ids) => edit(() => SetPlaylistTracks(drive, i, ids)),
    movePlaylist: (i, to) => edit(() => MovePlaylist(drive, i, to)),
  }
  // the checked songs: add to a playlist
  const addSelectedTo = async (v: string) => {
    const ids = (lib?.tracks ?? []).filter(t => selected.has(t.id)).map(t => t.id)
    if (!ids.length || v === '') return
    let ok: boolean
    if (v === 'new') {
      const names = new Set(playlists.map(p => p.name))
      let n = playlists.length + 1
      while (names.has(`プレイリスト ${n}`)) n++
      ok = await plOps.create(`プレイリスト ${n}`, ids)
    } else {
      ok = await plOps.moveSongs(-1, Number(v), ids, -1)
    }
    if (ok) setSelected(new Set())
  }
  const doDelete = async () => {
    setConfirmDelete(false)
    const n = selected.size
    if (await edit(() => RemoveTracks(drive, [...selected]), `${n} 曲を削除しました`)) setSelected(new Set())
  }

  // a queued song dropped on a playlist on the player: it will be added to that playlist
  const queueInto = (id: string, p: core.PlaylistInfo) => {
    setQueue(q => moveQTrack(q, id, `pl:${p.uid}`, -1, p.name))
    setTab('queue')
  }
  // a search result dropped on a playlist: download it into that playlist
  const videoInto = async (v: DraggedVideo, p: core.PlaylistInfo) => {
    let split = true
    try { split = localStorage.getItem('wmu.split') !== '0' } catch { /* default */ }
    dlTargets.current.set(v.id, { uid: p.uid, name: p.name })
    try {
      await Download([main.DownloadRequest.createFrom({ key: v.id, url: v.url, album: '', split })])
      notify('ok', `「${v.title}」をダウンロードして、「${p.name}」に追加する曲として転送キューに入れます`)
    } catch (e) {
      dlTargets.current.delete(v.id)
      notify('error', String(e))
    }
  }
  const split = () => setAsk({
    title: `アルバムの ${lib?.grouped ?? 0} 曲を曲ごとに分けますか？`,
    text: 'アルバムにまとまっている曲を 1 曲ずつのアルバムにして、曲ごとにジャケットを付けられるようにします。元のアルバムは、同じ名前・同じ曲順のプレイリストになります。ジャケットは今のものを引き継ぎます。「Walkman に転送」を押すまで書き込みません。',
    ok: '分ける',
    run: () => edit(() => SplitAlbums(drive), '曲ごとに分けました', []),
  })

  // asks before an action that drops the edits not written yet
  const unlessChanges = (what: string, run: () => void) => {
    if (changes.length === 0) { run(); return }
    setAsk({
      title: `書き込んでいない変更が ${changes.length} 件あります`,
      text: `${what}と、まだ Walkman に書き込んでいない変更（削除・編集・プレイリストなど）は取り消されます。`,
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

  const pickGen = async (gen: number) => {
    setBusy('世代を設定中…')
    try {
      await SetGeneration(drive, gen)
      setGenOpen(false)
      await refreshLibrary(drive)
      if (queue.some(g => g.tracks.some(t => t.state !== 'done'))) {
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
              {lib && !lib.genError && <span className="muted">{lib.tracks.length} 曲・{playlists.length} プレイリスト・{fmtMs(lib.totalMs)}</span>}
            </>
          )}
        </div>
        <button className="ghost" onClick={() => { refreshDevices(); refreshLibrary(drive) }} disabled={!!busy}>更新</button>
      </header>

      <main className="panes">
        <section className="pane">
          <div className="pane-head">
            <h2>Walkman の曲とプレイリスト</h2>
            {changes.length > 0 && (
              <button className="changes-chip" onClick={() => setShowChanges(v => !v)} title="まだ Walkman に書き込んでいない変更">
                未反映の変更 {changes.length} 件 {showChanges ? '▴' : '▾'}
              </button>
            )}
            <div className="spacer" />
            {selected.size > 0 && (
              <>
                <select className="pl-add" value="" disabled={!!busy} onChange={e => addSelectedTo(e.target.value)}>
                  <option value="">{selected.size} 曲をプレイリストに追加…</option>
                  {playlists.map(p => <option key={p.uid} value={p.index}>{p.name}</option>)}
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
          ) : (
            <WalkmanPane lib={lib} covers={covers} selected={selected} setSelected={setSelected} pending={pendingInto}
              ops={plOps} onEdit={setEditing} onQueueDrop={queueInto} onVideoDrop={videoInto} onSplit={split} busy={!!busy} />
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
            {tab === 'queue' && <span className="muted">{pendingCount} 曲・{fmtMs(pendingMs)}</span>}
            <div className="spacer" />
            {tab === 'queue' && queue.length > 0 && (
              <button className="ghost" disabled={!!busy}
                onClick={() => { queue.forEach(g => { ClearCover(`grp:${g.gid}`); g.tracks.forEach(removeTrack) }); setQueue([]) }}>
                クリア
              </button>
            )}
          </div>
          {tab === 'queue' && (
            <QueuePane groups={queue} setGroups={setQueue} playlists={playlists} busy={!!busy} dragging={dragging}
              onRemoveTrack={removeTrack} onError={msg => notify('error', msg)} />
          )}
          <SearchPane hidden={tab !== 'search'} onDownloaded={onDownloaded} onError={onSearchError} />
          <div className="footer">
            {progress ? (
              <div className="progress">
                <div className="bar"><div style={{ width: `${progress.total ? (progress.done / progress.total) * 100 : 0}%` }} /></div>
                <span className="muted">{progress.label}</span>
              </div>
            ) : (
              <span className={problem ? 'err' : 'muted'}>{problem || busy}</span>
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
              disabled={!drive || !lib || !!lib.genError || (pendingCount === 0 && changes.length === 0) || !!problem || tooBig || !!busy}>
              Walkman に転送（{[pendingCount > 0 || changes.length === 0 ? `${pendingCount} 曲` : '', changes.length > 0 ? `変更 ${changes.length} 件` : ''].filter(Boolean).join('・')}）
            </button>
          </div>
          {dragging && <div className="drop-overlay">ドロップしてキューに追加</div>}
        </section>
      </main>

      {genOpen && lib && <GenPicker lib={lib} onPick={g => unlessChanges('世代を変える', () => pickGen(g))} onClose={() => setGenOpen(false)} busy={!!busy} />}
      {editing && (
        <SongEditor drive={drive} track={editing} cover={covers[editing.id] ?? ''}
          registerCoverDrop={f => { editorDrop.current = f }}
          onError={msg => notify('error', msg)}
          onClose={(changed, msg) => {
            const id = editing.id
            setEditing(null)
            if (msg) notify('ok', msg)
            if (changed) refreshLibrary(drive, [id])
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
