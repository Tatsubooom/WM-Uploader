import { useState } from 'react'
import { core, main } from '../wailsjs/go/models'
import { DeviceAlbum } from './AlbumEditor'
import { DraggedVideo, QTrack, TRACK_MIME, VIDEO_MIME, fmtMs, limits } from './util'

export const DEV_TRACK_MIME = 'application/x-wmu-devtrack'

type Props = {
  lib: main.LibraryView | null
  albums: DeviceAlbum[]
  selected: Set<number>
  setSelected: (f: (s: Set<number>) => Set<number>) => void
  onEdit: (a: DeviceAlbum) => void
  onMove: (ids: number[], target: DeviceAlbum) => void
  /** queued tracks that will be added to each album (key: ID of the album's first track) */
  pending: Map<number, QTrack[]>
  /** a track of the transfer queue dropped on an album */
  onQueueDrop: (queueTrackId: string, target: DeviceAlbum) => void
  /** a search result dropped on an album: download it into that album */
  onVideoDrop: (v: DraggedVideo, target: DeviceAlbum) => void
  busy: boolean
}

const albumKey = (a: { artist: string; album: string }) => `${a.artist}\u0000${a.album}`

/** Groups device tracks (sorted by artist, album, track number) into albums. */
export function deviceAlbums(lib: main.LibraryView | null, covers: Record<string, string>): DeviceAlbum[] {
  const out: DeviceAlbum[] = []
  for (const t of lib?.tracks ?? []) {
    const last = out[out.length - 1]
    if (last && last.artist === t.artist && last.album === t.album) last.tracks.push(t)
    else out.push({ artist: t.artist, album: t.album, tracks: [t], cover: '' })
  }
  for (const a of out) a.cover = covers[albumKey(a)] ?? ''
  return out
}

/** Tracks of an album in the order used to pick its cover: lowest track number first. */
export function coverOrder(tracks: core.TrackInfo[]) {
  return [...tracks].sort((x, y) => (x.trackNo || 1e9) - (y.trackNo || 1e9) || x.id - y.id)
}

export { albumKey }

const ACCEPT = [DEV_TRACK_MIME, TRACK_MIME, VIDEO_MIME]

export default function LibraryPane({ lib, albums, selected, setSelected, onEdit, onMove, pending, onQueueDrop, onVideoDrop, busy }: Props) {
  const [over, setOver] = useState('')
  const toggle = (ids: number[], on: boolean) => setSelected(s => {
    const n = new Set(s)
    ids.forEach(id => (on ? n.add(id) : n.delete(id)))
    return n
  })
  return (
    <div className="scroll">
      {!lib && <div className="empty">Walkman をつなぐと、ここに曲が表示されます</div>}
      {lib && lib.tracks.length === 0 && <div className="empty">曲は入っていません</div>}
      {albums.map(g => {
        const ids = g.tracks.map(t => t.id)
        const ms = g.tracks.reduce((s, t) => s + t.lengthMs, 0)
        const key = albumKey(g)
        const adds = pending.get(g.tracks[0].id) ?? []
        const lastNo = Math.max(0, ...g.tracks.map(t => t.trackNo))
        return (
          <div className={`album ${over === key ? 'drop-into' : ''}`} key={`${key}/${g.tracks[0].id}`}
            onDragOver={e => {
              if (busy || !ACCEPT.some(m => e.dataTransfer.types.includes(m))) return
              e.preventDefault()
              setOver(key)
            }}
            onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver('') }}
            onDrop={e => {
              setOver('')
              const dev = e.dataTransfer.getData(DEV_TRACK_MIME)
              const q = e.dataTransfer.getData(TRACK_MIME)
              const v = e.dataTransfer.getData(VIDEO_MIME)
              if (!dev && !q && !v) return
              e.preventDefault()
              if (dev) {
                const moving = dev.split(',').map(Number).filter(id => !ids.includes(id))
                if (moving.length) onMove(moving, g)
              } else if (q) {
                onQueueDrop(q, g)
              } else {
                try { onVideoDrop(JSON.parse(v), g) } catch { /* not ours */ }
              }
            }}>
            <div className="album-head">
              <div className="dev-cover" data-cover-drop={limits.covers ? `dev:${g.tracks[0].id}` : undefined}
                title={limits.covers ? '画像をドロップするとジャケットを変更できます' : ''}>
                {g.cover ? <img className="jacket" src={g.cover} alt="" /> : <div className="noimg">♪</div>}
              </div>
              <div className="album-meta">
                <div className="album-title">{g.album || 'Unknown Album'}</div>
                <div className="muted">{g.artist} ・ {g.tracks.length} 曲 ・ {fmtMs(ms)}{adds.length > 0 ? ` ・ ＋${adds.length} 曲（転送待ち）` : ''}</div>
              </div>
              <button className="ghost small-btn" disabled={busy} onClick={() => onEdit(g)}>編集</button>
              <input type="checkbox" title="アルバムの曲をすべて選択"
                checked={ids.every(id => selected.has(id))}
                onChange={e => toggle(ids, e.target.checked)} />
            </div>
            {g.tracks.map(t => (
              <label className="track" key={t.id} draggable={!busy}
                title="ドラッグして別のアルバムへ移動"
                onDragStart={e => {
                  // dragging a selected track moves the whole selection
                  const moving = selected.has(t.id) && selected.size > 1 ? [...selected] : [t.id]
                  e.dataTransfer.setData(DEV_TRACK_MIME, moving.join(','))
                  e.dataTransfer.effectAllowed = 'move'
                }}>
                <span className="handle">⋮⋮</span>
                <input type="checkbox" checked={selected.has(t.id)} onChange={e => toggle([t.id], e.target.checked)} />
                <span className="no">{t.trackNo > 0 ? t.trackNo : ''}</span>
                <span className="title">{t.title}</span>
                <span className="muted codec">{t.codec}</span>
                <span className="muted len">{fmtMs(t.lengthMs)}</span>
              </label>
            ))}
            {adds.map((t, i) => (
              <div className="track pending" key={t.id} title="転送キューにある曲です。「Walkman に転送」でこのアルバムに入ります">
                <span className="handle" />
                <span className="badge conv">転送待ち</span>
                <span className="no">{lastNo + i + 1}</span>
                <span className="title">{t.title}</span>
                <span className="muted len">{fmtMs(t.durationMs)}</span>
              </div>
            ))}
          </div>
        )
      })}
      {albums.length > 0 && <div className="hint muted">
        曲を別のアルバムへドラッグすると移動できます（チェックした曲はまとめて移動）。転送キューの曲や検索結果も、ここのアルバムへドロップすると、そのアルバムに追加されます。
        {limits.covers ? '画像をアルバムの画像にドロップするとジャケットを変更できます。' : ''}
        変更は「Walkman に転送」を押すまで書き込みません。
      </div>}
    </div>
  )
}
