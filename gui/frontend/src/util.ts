import { main } from '../wailsjs/go/models'

/** Limits of the player shown now; App sets them from LibraryView.profile when a player is opened. */
export const limits = { artistMax: 12, covers: true, aac: true }
/** artistMax 0 = no width limit (older players): only the 61-character DB limit, checked by the backend. */
export const artistOver = (w: number) => limits.artistMax > 0 && w > limits.artistMax
export const artistLimitText = () =>
  limits.artistMax > 0 ? `全角 ${limits.artistMax / 2} 文字 / 半角 ${limits.artistMax} 文字まで` : '61 文字まで'
export const IMAGE_EXT = /\.(jpe?g|png|webp)$/i
/** a track of the transfer queue being dragged: its queue ID */
export const TRACK_MIME = 'application/x-wmu-track'
/** songs on the player being dragged: JSON {ids, from} (from = playlist index, -1 = not from a playlist) */
export const DEV_TRACK_MIME = 'application/x-wmu-devtrack'
export type DraggedSongs = { ids: number[]; from: number }
/** a playlist being dragged (to reorder): its index */
export const PLAYLIST_MIME = 'application/x-wmu-playlist'
/** a search result dragged onto a playlist: JSON {id, url, title} */
export const VIDEO_MIME = 'application/x-wmu-video'
export type DraggedVideo = { id: string; url: string; title: string }
/** names on the player: 61 UTF-16 code units */
export const NAME_MAX = 61

export function fmtMs(ms: number) {
  const s = Math.round(ms / 1000)
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}` : `${m}:${String(sec).padStart(2, '0')}`
}

export function fmtBytes(n: number) {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GB`
  return `${(n / (1 << 20)).toFixed(0)} MB`
}

export type Crop = { x: number; y: number; side: number }

/** A song waiting in the transfer queue. coverKey/coverUrl replace the cover found in the file. */
export type QTrack = main.QueueItem & {
  state?: 'done' | 'error'; stateMsg?: string
  coverKey?: string; coverUrl?: string
  /** the last crop made in the cover editor (pixels of the original picture) */
  crop?: Crop
}

/** The cover a queued song gets: its own replacement, else the one found in the file. */
export function trackCover(t: QTrack): { key: string; url: string } {
  if (t.coverKey) return { key: t.coverKey, url: t.coverUrl ?? '' }
  return t.cover ? { key: t.id, url: t.cover } : { key: '', url: '' }
}

/**
 * Queued songs grouped by where they go: a new playlist (dest "new", named name), a playlist on
 * the player (dest "pl", its uid), or no playlist (dest "none"; there is at most one such group).
 */
export type QGroup = {
  gid: string
  key: string // used to merge later drops into the same group
  dest: 'new' | 'pl' | 'none'
  name: string
  uid: number
  tracks: QTrack[]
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

function noneGroup(out: QGroup[]): QGroup {
  let g = out.find(x => x.dest === 'none')
  if (!g) {
    g = { gid: newGid(), key: 'none', dest: 'none', name: '', uid: 0, tracks: [] }
    out.push(g)
  }
  return g
}

/**
 * Adds probed files to the queue: a dropped folder / zip / named download becomes a new playlist,
 * single songs go to "no playlist".
 */
export function groupIntoGroups(existing: QGroup[], items: main.QueueItem[]): QGroup[] {
  const out = existing.map(g => ({ ...g, tracks: [...g.tracks] }))
  const touched = new Set<string>()
  for (const it of items) {
    let g: QGroup
    if (it.group) {
      const key = `${it.dir}|${it.group}`
      let f = out.find(x => x.key === key)
      if (!f) {
        f = { gid: newGid(), key, dest: 'new', name: it.group.slice(0, NAME_MAX), uid: 0, tracks: [] }
        out.push(f)
      }
      g = f
      touched.add(g.gid)
    } else {
      g = noneGroup(out)
    }
    g.tracks.push(it)
  }
  for (const g of out) {
    if (!touched.has(g.gid)) continue
    g.tracks.sort((x, y) => {
      const nx = x.trackNo || 1e9, ny = y.trackNo || 1e9
      return nx !== ny ? nx - ny : x.fileName.localeCompare(y.fileName, 'ja')
    })
  }
  return out
}

/** Adds probed items to the group that goes into the playlist uid on the player (created if needed). */
export function addToPlaylistGroup(existing: QGroup[], items: main.QueueItem[], uid: number, name: string): QGroup[] {
  const out = existing.map(g => ({ ...g, tracks: [...g.tracks] }))
  let g = out.find(x => x.dest === 'pl' && x.uid === uid)
  if (!g) {
    g = { gid: newGid(), key: `pl|${uid}`, dest: 'pl', name, uid, tracks: [] }
    out.push(g)
  }
  g.tracks.push(...items)
  return out
}

/**
 * Moves queued song `id` to group `toGid` before index `toIndex` (end when -1); empty groups disappear.
 * toGid may also be "__new__" (a new playlist), "__none__" (no playlist) or "pl:<uid>" (that playlist).
 */
export function moveQTrack(groups: QGroup[], id: string, toGid: string, toIndex: number, plName = ''): QGroup[] {
  let moving: QTrack | undefined
  let fromGid = ''
  let fromIndex = -1
  let out = groups.map(g => {
    const i = g.tracks.findIndex(t => t.id === id)
    if (i < 0) return g
    moving = g.tracks[i]
    fromGid = g.gid
    fromIndex = i
    return { ...g, tracks: g.tracks.filter(t => t.id !== id) }
  })
  if (!moving) return groups
  if (toGid === '__new__') {
    out.push({ gid: newGid(), key: `manual|${moving.id}`, dest: 'new', name: '新しいプレイリスト', uid: 0, tracks: [moving] })
    return out.filter(g => g.tracks.length > 0)
  }
  if (toGid === '__none__') {
    toGid = noneGroup(out).gid
  } else if (toGid.startsWith('pl:')) {
    const uid = Number(toGid.slice(3))
    out = addToPlaylistGroup(out, [], uid, plName)
    toGid = out.find(g => g.dest === 'pl' && g.uid === uid)!.gid
  }
  const dst = out.find(g => g.gid === toGid)
  if (!dst) return groups
  let idx = toIndex < 0 ? dst.tracks.length : toIndex
  if (fromGid === toGid && fromIndex < idx) idx-- // the song was removed above its target
  dst.tracks = [...dst.tracks.slice(0, idx), moving, ...dst.tracks.slice(idx)]
  return out.filter(g => g.tracks.length > 0)
}

/** Changes where a whole group goes; merges it into another group going to the same place. */
export function setGroupDest(groups: QGroup[], gid: string, dest: QGroup['dest'], uid = 0, name = ''): QGroup[] {
  const g = groups.find(x => x.gid === gid)
  if (!g) return groups
  const same = groups.find(x => x.gid !== gid && x.dest === dest && (dest === 'none' || (dest === 'pl' && x.uid === uid)))
  if (same && dest !== 'new') {
    return groups.filter(x => x.gid !== gid).map(x => (x.gid === same.gid ? { ...x, tracks: [...x.tracks, ...g.tracks] } : x))
  }
  return groups.map(x => (x.gid === gid
    ? { ...x, dest, uid: dest === 'pl' ? uid : 0, name: dest === 'pl' ? name : dest === 'new' ? (x.name || '新しいプレイリスト') : x.name }
    : x))
}
