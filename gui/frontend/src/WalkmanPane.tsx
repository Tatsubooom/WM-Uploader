import { useState } from 'react'
import { core, main } from '../wailsjs/go/models'
import {
  DEV_TRACK_MIME, DraggedSongs, DraggedVideo, NAME_MAX, PLAYLIST_MIME, QTrack, TRACK_MIME, VIDEO_MIME, fmtMs, limits,
} from './util'

/** Playlist edits; each is kept in the app until the transfer. They resolve to false on error. */
export type PlaylistOps = {
  create: (name: string, ids: number[]) => Promise<boolean>
  rename: (i: number, name: string) => Promise<boolean>
  remove: (i: number) => Promise<boolean>
  /** from = -1: songs not taken from a playlist (added); from === to: reorder */
  moveSongs: (from: number, to: number, ids: number[], at: number) => Promise<boolean>
  setTracks: (i: number, ids: number[]) => Promise<boolean>
  movePlaylist: (i: number, to: number) => Promise<boolean>
}

type Props = {
  lib: main.LibraryView | null
  /** song ID -> cover preview */
  covers: Record<number, string>
  selected: Set<number>
  setSelected: (f: (s: Set<number>) => Set<number>) => void
  /** queued songs per playlist UID (shown as "転送待ち") */
  pending: Map<number, QTrack[]>
  ops: PlaylistOps
  onEdit: (t: core.TrackInfo) => void
  onQueueDrop: (queueTrackId: string, p: core.PlaylistInfo) => void
  onVideoDrop: (v: DraggedVideo, p: core.PlaylistInfo) => void
  onSplit: () => void
  busy: boolean
}

const has = (e: React.DragEvent, m: string) => e.dataTransfer.types.includes(m)
const readSongs = (e: React.DragEvent): DraggedSongs | null => {
  try { return JSON.parse(e.dataTransfer.getData(DEV_TRACK_MIME)) } catch { return null }
}

/** The songs on the player: playlists (like albums used to be) and the songs in no playlist. */
export default function WalkmanPane({ lib, covers, selected, setSelected, pending, ops, onEdit, onQueueDrop, onVideoDrop, onSplit, busy }: Props) {
  const [newName, setNewName] = useState('')
  const [closed, setClosed] = useState<Set<number>>(new Set()) // playlist UIDs
  const [renaming, setRenaming] = useState<{ i: number; name: string } | null>(null)
  const [confirmDel, setConfirmDel] = useState<core.PlaylistInfo | null>(null)
  const [over, setOver] = useState('') // drop target: "pl:<i>", "pl:<i>:<j>" or "loose"
  const [showAll, setShowAll] = useState(false)

  if (!lib) return <div className="scroll"><div className="empty">Walkman をつなぐと、ここに曲とプレイリストが表示されます</div></div>
  const byId = new Map(lib.tracks.map(t => [t.id, t]))
  const pls = lib.playlists
  const inPl = new Set(pls.flatMap(p => p.tracks))
  const loose = showAll ? lib.tracks : lib.tracks.filter(t => !inPl.has(t.id))

  const toggle = (ids: number[], on: boolean) => setSelected(s => {
    const n = new Set(s)
    ids.forEach(id => (on ? n.add(id) : n.delete(id)))
    return n
  })
  const dragSongs = (e: React.DragEvent, id: number, from: number) => {
    // dragging a checked song moves all checked songs (in list order)
    const ids = selected.has(id) && selected.size > 1 ? lib.tracks.filter(t => selected.has(t.id)).map(t => t.id) : [id]
    e.dataTransfer.setData(DEV_TRACK_MIME, JSON.stringify({ ids, from }))
    e.dataTransfer.effectAllowed = 'move'
  }
  const nameLen = newName.trim().length
  const create = async () => { if (await ops.create(newName, [])) setNewName('') }

  const row = (t: core.TrackInfo, opts: { no?: number; pl?: core.PlaylistInfo; j?: number }) => {
    const { pl, j } = opts
    const dropKey = pl ? `pl:${pl.index}:${j}` : ''
    return (
      <div key={`${pl?.uid ?? 'x'}-${t.id}`} className={`track song ${over === dropKey && dropKey ? 'drop-before' : ''}`}
        draggable={!busy} title="ドラッグでプレイリストへ追加・移動、並べ替え"
        onDragStart={e => dragSongs(e, t.id, pl ? pl.index : -1)}
        onDragOver={pl ? e => {
          if (busy || !(has(e, DEV_TRACK_MIME) || has(e, TRACK_MIME))) return
          e.preventDefault(); e.stopPropagation(); setOver(dropKey)
        } : undefined}
        onDrop={pl ? e => {
          setOver('')
          const s = readSongs(e)
          const q = e.dataTransfer.getData(TRACK_MIME)
          if (!s && !q) return
          e.preventDefault(); e.stopPropagation()
          if (s) ops.moveSongs(s.from, pl.index, s.ids, j!)
          else onQueueDrop(q, pl)
        } : undefined}>
        <span className="handle">⋮⋮</span>
        <input type="checkbox" checked={selected.has(t.id)} onChange={e => toggle([t.id], e.target.checked)} />
        {limits.covers && (
          <div className="song-cover" data-cover-drop={`song:${t.id}`} title="画像をドロップするとジャケットを変更できます">
            {covers[t.id] ? <img src={covers[t.id]} alt="" /> : <span>♪</span>}
          </div>
        )}
        {opts.no !== undefined && <span className="no">{opts.no}</span>}
        <span className="title" onDoubleClick={() => onEdit(t)}>{t.title}<span className="muted"> ・ {t.artist}</span></span>
        <span className="muted len">{fmtMs(t.lengthMs)}</span>
        <div className="row-actions">
          {pl && <>
            <button className="link" title="上へ" disabled={busy || j === 0} onClick={() => ops.moveSongs(pl.index, pl.index, [t.id], j! - 1)}>↑</button>
            <button className="link" title="下へ" disabled={busy || j === pl.tracks.length - 1} onClick={() => ops.moveSongs(pl.index, pl.index, [t.id], j! + 2)}>↓</button>
          </>}
          <button className="link" disabled={busy} onClick={() => onEdit(t)} title="曲名・アーティスト・ジャケットを変える、曲を削除する">編集</button>
          {pl && <button className="link" title="プレイリストから外す（曲は Walkman に残ります）" disabled={busy}
            onClick={() => ops.setTracks(pl.index, pl.tracks.filter(x => x !== t.id))}>✕</button>}
        </div>
      </div>
    )
  }

  return (
    <div className="scroll">
      {lib.grouped > 0 && (
        <div className="banner">
          <span>アルバムにまとまっている曲が {lib.grouped} 曲あります。曲ごとにジャケットを付けるには、曲ごとに分けてください（アルバムは同じ名前・同じ曲順のプレイリストになります）。</span>
          <button className="small-btn" disabled={busy} onClick={onSplit}>曲ごとに分ける</button>
        </div>
      )}
      <div className="pl-new">
        <input placeholder="新しいプレイリストの名前" value={newName} maxLength={80}
          onChange={e => setNewName(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter' && nameLen > 0 && nameLen <= NAME_MAX && !busy) create() }} />
        <span className={`count ${nameLen > NAME_MAX ? 'over' : ''}`}>{nameLen}/{NAME_MAX}</span>
        <button className="primary" disabled={busy || nameLen === 0 || nameLen > NAME_MAX} onClick={create}>作成</button>
      </div>

      {pls.map(p => {
        const isOpen = !closed.has(p.uid)
        const adds = pending.get(p.uid) ?? []
        const first = p.tracks.find(id => covers[id])
        const key = `pl:${p.index}`
        return (
          <div key={p.uid} className={`album playlist ${over === key ? 'drop-into' : ''}`}
            onDragOver={e => {
              if (busy) return
              const ok = has(e, DEV_TRACK_MIME) || has(e, TRACK_MIME) || has(e, VIDEO_MIME) || has(e, PLAYLIST_MIME)
              if (!ok) return
              e.preventDefault(); setOver(key)
            }}
            onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver('') }}
            onDrop={e => {
              setOver('')
              const s = readSongs(e)
              const q = e.dataTransfer.getData(TRACK_MIME)
              const v = e.dataTransfer.getData(VIDEO_MIME)
              const pl = e.dataTransfer.getData(PLAYLIST_MIME)
              e.preventDefault()
              if (s) ops.moveSongs(s.from, p.index, s.ids, -1)
              else if (q) onQueueDrop(q, p)
              else if (v) { try { onVideoDrop(JSON.parse(v), p) } catch { /* not ours */ } }
              else if (pl !== '' && Number(pl) !== p.index) ops.movePlaylist(Number(pl), p.index)
            }}>
            <div className="album-head" draggable={!busy && !renaming}
              onDragStart={e => e.dataTransfer.setData(PLAYLIST_MIME, String(p.index))}>
              <button className="ghost small-btn chevron" onClick={() => setClosed(s => {
                const n = new Set(s)
                n.has(p.uid) ? n.delete(p.uid) : n.add(p.uid)
                return n
              })} title={isOpen ? '閉じる' : '開く'}>{isOpen ? '▾' : '▸'}</button>
              {limits.covers && (first ? <img className="jacket" src={covers[first]} alt="" /> : <div className="noimg">♪</div>)}
              <div className="album-meta" onDoubleClick={() => setRenaming({ i: p.index, name: p.name })}>
                {renaming?.i === p.index ? (
                  <input autoFocus value={renaming.name} maxLength={80}
                    onChange={e => setRenaming({ i: p.index, name: e.target.value })}
                    onKeyDown={async e => {
                      if (e.key === 'Escape') setRenaming(null)
                      if (e.key === 'Enter') {
                        const n = renaming.name.trim()
                        if (n === p.name || (n && n.length <= NAME_MAX && await ops.rename(p.index, n))) setRenaming(null)
                      }
                    }}
                    onBlur={() => setRenaming(null)} />
                ) : <div className="album-title">{p.name}</div>}
                <div className="muted">
                  {p.tracks.length} 曲 ・ {fmtMs(p.lengthMs)}
                  {adds.length > 0 && ` ・ ＋${adds.length} 曲（転送待ち）`}
                  {p.tracks.length === 0 && adds.length === 0 && ' ・ 曲がないと本体には表示されません'}
                </div>
              </div>
              <button className="ghost small-btn" disabled={busy} onClick={() => setRenaming({ i: p.index, name: p.name })}>名前</button>
              <button className="ghost small-btn" disabled={busy} onClick={() => setConfirmDel(p)}>削除</button>
              <input type="checkbox" title="プレイリストの曲をすべて選択" disabled={p.tracks.length === 0}
                checked={p.tracks.length > 0 && p.tracks.every(id => selected.has(id))}
                onChange={e => toggle(p.tracks, e.target.checked)} />
            </div>
            {isOpen && p.tracks.map((id, j) => {
              const t = byId.get(id)
              return t ? row(t, { no: j + 1, pl: p, j }) : null
            })}
            {isOpen && adds.map((t, i) => (
              <div className="track pending" key={t.id} title="転送キューにある曲です。「Walkman に転送」でこのプレイリストに入ります">
                <span className="badge conv">転送待ち</span>
                <span className="no">{p.tracks.length + i + 1}</span>
                <span className="title">{t.title}<span className="muted"> ・ {t.artist || 'Unknown'}</span></span>
                <span className="muted len">{fmtMs(t.durationMs)}</span>
              </div>
            ))}
            {isOpen && p.tracks.length === 0 && adds.length === 0 && (
              <div className="muted pl-empty">曲をここへドラッグしてください（下の曲、転送キューの曲、検索結果）</div>
            )}
          </div>
        )
      })}

      <div className={`album loose ${over === 'loose' ? 'drop-into' : ''}`}
        onDragOver={e => {
          if (busy || !has(e, DEV_TRACK_MIME)) return
          e.preventDefault(); setOver('loose')
        }}
        onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver('') }}
        onDrop={e => {
          setOver('')
          const s = readSongs(e)
          if (!s || s.from < 0) return
          e.preventDefault()
          // dropped here from a playlist: take the songs out of it
          const p = pls[s.from]
          if (p) ops.setTracks(p.index, p.tracks.filter(id => !s.ids.includes(id)))
        }}>
        <div className="album-head">
          <div className="album-meta">
            <div className="album-title">{showAll ? 'すべての曲' : 'プレイリストに入っていない曲'}</div>
            <div className="muted">{loose.length} 曲{!showAll && pls.length > 0 ? ' ・ プレイリストの曲をここへドラッグすると、そのプレイリストから外します' : ''}</div>
          </div>
          <label className="check"><input type="checkbox" checked={showAll} onChange={e => setShowAll(e.target.checked)} />すべての曲</label>
          <input type="checkbox" title="すべて選択" disabled={loose.length === 0}
            checked={loose.length > 0 && loose.every(t => selected.has(t.id))}
            onChange={e => toggle(loose.map(t => t.id), e.target.checked)} />
        </div>
        {loose.map(t => row(t, {}))}
        {loose.length === 0 && <div className="muted pl-empty">{lib.tracks.length === 0 ? '曲は入っていません。右の転送キューに曲を入れて転送してください' : 'すべての曲がどれかのプレイリストに入っています'}</div>}
      </div>
      <div className="hint muted">
        曲はプレイリストへドラッグすると追加（プレイリスト同士なら移動）、プレイリストの中では並べ替えられます。チェックした曲はまとめて動きます。
        {limits.covers ? '画像を曲のジャケットにドロップすると、その曲のジャケットになります。' : ''}
        変更は「Walkman に転送」を押すまで書き込みません。
      </div>

      {confirmDel && (
        <div className="modal-bg" onClick={() => setConfirmDel(null)}>
          <div className="modal" onClick={e => e.stopPropagation()}>
            <h3>プレイリスト「{confirmDel.name}」を削除しますか？</h3>
            <p className="muted">曲は Walkman に残ります。「Walkman に転送」を押したときに反映します。</p>
            <div className="modal-actions">
              <div className="spacer" />
              <button className="ghost" onClick={() => setConfirmDel(null)}>キャンセル</button>
              <button className="danger" onClick={async () => { const i = confirmDel.index; setConfirmDel(null); await ops.remove(i) }}>削除する</button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
