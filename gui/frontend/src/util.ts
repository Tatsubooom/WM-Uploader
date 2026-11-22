import { main } from '../wailsjs/go/models'

/** Limits of the player shown now; App sets them from LibraryView.profile when a player is opened. */
export const limits = { artistMax: 12, covers: true, aac: true }
/** artistMax 0 = no width limit (older players): only the 61-character DB limit, checked by the backend. */
export const artistOver = (w: number) => limits.artistMax > 0 && w > limits.artistMax
export const artistLimitText = () =>
  limits.artistMax > 0 ? `全角 ${limits.artistMax / 2} 文字 / 半角 ${limits.artistMax} 文字まで` : '61 文字まで'
export const IMAGE_EXT = /\.(jpe?g|png|webp)$/i
export const TRACK_MIME = 'application/x-wmu-track'
/** a search result dragged onto an album on the player: JSON {id, url, title} */
export const VIDEO_MIME = 'application/x-wmu-video'
export type DraggedVideo = { id: string; url: string; title: string }

export function fmtMs(ms: number) {
  const s = Math.round(ms / 1000)
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}` : `${m}:${String(sec).padStart(2, '0')}`
}

export function fmtBytes(n: number) {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GB`
  return `${(n / (1 << 20)).toFixed(0)} MB`
}

/** A track waiting in the transfer queue. */
export type QTrack = main.QueueItem & { state?: 'done' | 'error'; stateMsg?: string }

/** An album in the transfer queue: shared name, artist and cover; tracks in transfer order. */
export type QAlbum = {
  gid: string
  key: string // grouping key, used to merge later drops into the same album
  name: string
  artist: string
  artistWidth: number
  coverKey: string // explicit album cover ("album:<gid>"), "" = use the first track's own cover
  coverUrl: string
  tracks: QTrack[]
  /** set when the tracks go into an album already on the player (name, artist and cover come from it) */
  target?: Target
  /** the last crop made in the cover editor (pixels of the original picture) */
  crop?: Crop
}

/** An album on the player, identified by one of its tracks (its name may still change in the app). */
export type Target = { id: number; album: string; artist: string }
export type Crop = { x: number; y: number; side: number }

/** Adds probed items to the queue album that goes into target (created if needed). */
export function addToTarget(existing: QAlbum[], items: main.QueueItem[], target: Target): QAlbum[] {
  const out = existing.map(a => ({ ...a, tracks: [...a.tracks] }))
  let al = out.find(a => a.target?.id === target.id)
  if (!al) {
    al = {
      gid: newGid(), key: `dev|${target.id}`, name: target.album, artist: target.artist, artistWidth: 0,
      coverKey: '', coverUrl: '', tracks: [], target,
    }
    out.push(al)
  }
  al.tracks.push(...items)
  return out
}

export function albumCover(a: QAlbum): { key: string; url: string } {
  if (a.coverKey) return { key: a.coverKey, url: a.coverUrl }
  const t = a.tracks.find(t => t.cover)
  return t ? { key: t.id, url: t.cover } : { key: '', url: '' }
}

export function modeLabel(t: main.QueueItem) {
  switch (t.mode) {
    case 'mp3-copy': return { text: 'MP3 そのまま', conv: false }
    case 'aac-copy': return { text: 'AAC そのまま', conv: false }
    default: return { text: t.reason || '変換', conv: true }
  }
}

let gidSeq = 0
export const newGid = () => `g${++gidSeq}`

/** Groups probed files into queue albums (merging into existing ones with the same key). */
export function groupIntoAlbums(existing: QAlbum[], items: main.QueueItem[]): QAlbum[] {
  const out = existing.map(a => ({ ...a, tracks: [...a.tracks] }))
  const touched = new Set<string>()
  for (const it of items) {
    const key = it.album ? `${it.dir}|${it.album}` : it.fromFolder ? `${it.dir}|` : `single|${it.id}`
    let al = out.find(a => a.key === key)
    if (!al) {
      al = {
        gid: newGid(), key, name: it.album || (it.fromFolder ? it.folder : it.title),
        artist: it.artist || '', artistWidth: it.artist ? it.artistWidth : 0, coverKey: '', coverUrl: '', tracks: [],
      }
      out.push(al)
    }
    al.tracks.push(it)
    touched.add(al.gid)
  }
  for (const a of out) {
    if (!touched.has(a.gid)) continue
    a.tracks.sort((x, y) => {
      const nx = x.trackNo || 1e9, ny = y.trackNo || 1e9
      return nx !== ny ? nx - ny : x.fileName.localeCompare(y.fileName, 'ja')
    })
  }
  return out
}
