import { core, main } from '../wailsjs/go/models'
import { DeviceAlbum } from './AlbumEditor'
import { fmtMs } from './util'

type Props = {
  lib: main.LibraryView | null
  albums: DeviceAlbum[]
  selected: Set<number>
  setSelected: (f: (s: Set<number>) => Set<number>) => void
  onEdit: (a: DeviceAlbum) => void
  busy: boolean
}

/** Groups device tracks (already sorted by artist, album, track number) into albums. */
export function deviceAlbums(lib: main.LibraryView | null, covers: Record<number, string>): DeviceAlbum[] {
  const out: DeviceAlbum[] = []
  for (const t of lib?.tracks ?? []) {
    const last = out[out.length - 1]
    if (last && last.artist === t.artist && last.album === t.album) last.tracks.push(t)
    else out.push({ artist: t.artist, album: t.album, tracks: [t], cover: '' })
  }
  for (const a of out) a.cover = covers[a.tracks[0].id] ?? ''
  return out
}

export default function LibraryPane({ lib, albums, selected, setSelected, onEdit, busy }: Props) {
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
        return (
          <div className="album" key={`${g.artist}/${g.album}/${g.tracks[0].id}`}>
            <div className="album-head">
              {g.cover ? <img src={g.cover} alt="" /> : <div className="noimg">♪</div>}
              <div className="album-meta">
                <div className="album-title">{g.album || 'Unknown Album'}</div>
                <div className="muted">{g.artist} ・ {g.tracks.length} 曲 ・ {fmtMs(ms)}</div>
              </div>
              <button className="ghost small-btn" disabled={busy} onClick={() => onEdit(g)}>編集</button>
              <input type="checkbox" title="アルバムの曲をすべて選択"
                checked={ids.every(id => selected.has(id))}
                onChange={e => toggle(ids, e.target.checked)} />
            </div>
            {g.tracks.map((t: core.TrackInfo) => (
              <label className="track" key={t.id}>
                <input type="checkbox" checked={selected.has(t.id)} onChange={e => toggle([t.id], e.target.checked)} />
                <span className="no">{t.trackNo > 0 ? t.trackNo : ''}</span>
                <span className="title">{t.title}</span>
                <span className="muted codec">{t.codec}</span>
                <span className="muted len">{fmtMs(t.lengthMs)}</span>
              </label>
            ))}
          </div>
        )
      })}
    </div>
  )
}
