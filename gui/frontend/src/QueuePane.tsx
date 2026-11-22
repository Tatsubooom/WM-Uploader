import { useState } from 'react'
import { ArtistWidth, ChooseCover } from '../wailsjs/go/main/App'
import { core } from '../wailsjs/go/models'
import CoverEditor from './CoverEditor'
import MetaSearch from './MetaSearch'
import {
  NAME_MAX, QGroup, QTrack, TRACK_MIME, artistLimitText, artistOver, fmtMs, limits, modeLabel, moveQTrack, setGroupDest,
  trackCover,
} from './util'

type Props = {
  groups: QGroup[]
  setGroups: (f: (g: QGroup[]) => QGroup[]) => void
  /** playlists on the player (as edited in the app), offered as destinations */
  playlists: core.PlaylistInfo[]
  busy: boolean
  dragging: boolean
  onRemoveTrack: (t: QTrack) => void
  onError: (msg: string) => void
}

/** Name of the playlist a group goes into ("" for none). */
export function groupLabel(g: QGroup, playlists: core.PlaylistInfo[]) {
  if (g.dest === 'pl') return playlists.find(p => p.uid === g.uid)?.name ?? g.name
  return g.dest === 'new' ? g.name : ''
}

export default function QueuePane({ groups, setGroups, playlists, busy, dragging, onRemoveTrack, onError }: Props) {
  const [dropTarget, setDropTarget] = useState('') // "gid:index"
  const [metaFor, setMetaFor] = useState('') // gid
  const [cropFor, setCropFor] = useState('') // queue track ID
  const [bulkArtist, setBulkArtist] = useState<Record<string, string>>({})
  const update = (gid: string, patch: Partial<QGroup>) => setGroups(gs => gs.map(g => (g.gid === gid ? { ...g, ...patch } : g)))
  const updateTrack = (id: string, patch: Partial<QTrack>) =>
    setGroups(gs => gs.map(g => ({ ...g, tracks: g.tracks.map(t => (t.id === id ? { ...t, ...patch } as QTrack : t)) })))
  const setArtist = async (ids: string[], v: string) => {
    const w = await ArtistWidth(v)
    setGroups(gs => gs.map(g => ({ ...g, tracks: g.tracks.map(t => (ids.includes(t.id) ? { ...t, artist: v, artistWidth: w } as QTrack : t)) })))
  }

  const onDrop = (e: React.DragEvent, gid: string, index: number) => {
    const id = e.dataTransfer.getData(TRACK_MIME)
    setDropTarget('')
    if (!id) return
    e.preventDefault()
    e.stopPropagation()
    setGroups(gs => moveQTrack(gs, id, gid, index))
  }
  const allowDrop = (e: React.DragEvent, target: string) => {
    if (!e.dataTransfer.types.includes(TRACK_MIME)) return
    e.preventDefault()
    e.stopPropagation()
    setDropTarget(target)
  }

  if (groups.length === 0) {
    return (
      <div className="scroll">
        <div className={`dropzone ${dragging ? 'active' : ''}`}>
          <div className="big">ここに曲やフォルダをドロップ</div>
          <div className="muted">曲は 1 曲ずつ転送します。曲ごとにジャケットを付けられます。</div>
          <div className="muted">フォルダや zip は、同じ名前の新しいプレイリストにまとまります。既存のプレイリストに入れるときは「追加先」で選ぶか、曲を左のプレイリストへドラッグしてください。</div>
          <div className="muted">{limits.aac
            ? 'YouTube の m4a（AAC）と 44.1kHz の MP3 はそのまま、それ以外は AAC 320kbps に変換して転送します。'
            : '44.1kHz の MP3 はそのまま、それ以外（AAC を含む）は MP3 320kbps に変換して転送します。この機種は AAC を転送しません。'}</div>
          <div className="muted">{limits.covers
            ? 'ジャケットは埋め込み画像・同名の画像・cover.jpg を自動で使います。画像を曲のジャケットにドロップすると差し替えられます。'
            : 'この機種はジャケットを表示できないので、画像は転送しません。'}</div>
        </div>
      </div>
    )
  }

  const cropTrack = groups.flatMap(g => g.tracks).find(t => t.id === cropFor)
  const metaGroup = groups.find(g => g.gid === metaFor)
  return (
    <div className="scroll">
      {groups.map(g => {
        const ms = g.tracks.reduce((s, t) => s + t.durationMs, 0)
        const nameLen = g.name.trim().length
        const ids = g.tracks.map(t => t.id)
        return (
          <div className={`qalbum ${g.dest === 'pl' ? 'into-dev' : ''} ${g.dest === 'none' ? 'no-pl' : ''}`} key={g.gid}
            data-cover-drop={limits.covers ? `grp:${g.gid}` : undefined}>
            <div className="qgroup-head">
              <select className="target" value={g.dest === 'pl' ? `pl:${g.uid}` : g.dest} disabled={busy}
                title="転送した曲をどのプレイリストに入れるか"
                onChange={e => {
                  const v = e.target.value
                  if (v.startsWith('pl:')) {
                    const p = playlists.find(x => x.uid === Number(v.slice(3)))
                    setGroups(gs => setGroupDest(gs, g.gid, 'pl', p?.uid ?? 0, p?.name ?? ''))
                  } else setGroups(gs => setGroupDest(gs, g.gid, v as QGroup['dest']))
                }}>
                <option value="new">新しいプレイリスト</option>
                {playlists.length > 0 && <optgroup label="Walkman のプレイリストに追加">
                  {playlists.map(p => <option key={p.uid} value={`pl:${p.uid}`}>{p.name}</option>)}
                </optgroup>}
                <option value="none">プレイリストに入れない</option>
              </select>
              {g.dest === 'new' && <>
                <input className="album-name" value={g.name} placeholder="プレイリスト名" maxLength={80}
                  onChange={e => update(g.gid, { name: e.target.value })} />
                <span className={`count ${nameLen === 0 || nameLen > NAME_MAX ? 'over' : ''}`}>{nameLen}/{NAME_MAX}</span>
              </>}
              {g.dest === 'pl' && <span className="album-name grow">{groupLabel(g, playlists)}<span className="muted small"> に追加</span></span>}
              {g.dest === 'none' && <span className="muted grow">曲だけを転送（プレイリストには入れません）</span>}
            </div>
            <div className="qgroup-sub row muted small">
              <span>{g.tracks.length} 曲・{fmtMs(ms)}</span>
              <input className="bulk-artist" placeholder="アーティストをまとめて設定" value={bulkArtist[g.gid] ?? ''}
                onChange={e => setBulkArtist(b => ({ ...b, [g.gid]: e.target.value }))}
                onKeyDown={e => { if (e.key === 'Enter') setArtist(ids, bulkArtist[g.gid] ?? '') }} />
              <button className="link" disabled={busy} onClick={() => setArtist(ids, bulkArtist[g.gid] ?? '')}>全曲に設定</button>
              <div className="spacer" />
              <button className="link" disabled={busy} title="MusicBrainz で曲名・曲順・アーティスト・ジャケットを探す"
                onClick={() => setMetaFor(g.gid)}>曲情報を検索</button>
              <button className="link" disabled={busy} onClick={() => g.tracks.forEach(onRemoveTrack)}>キューから外す</button>
            </div>
            <ol className="qtracks"
              onDragOver={e => allowDrop(e, `${g.gid}:-1`)}
              onDragLeave={() => setDropTarget('')}
              onDrop={e => onDrop(e, g.gid, -1)}>
              {g.tracks.map((t, i) => {
                const m = modeLabel(t)
                const c = trackCover(t)
                const over = artistOver(t.artistWidth)
                return (
                  <li key={t.id}
                    className={`qtrack qsong ${t.state ?? ''} ${dropTarget === `${g.gid}:${i}` ? 'drop-before' : ''}`}
                    draggable={!busy}
                    onDragStart={e => { e.dataTransfer.setData(TRACK_MIME, t.id); e.dataTransfer.effectAllowed = 'move' }}
                    onDragOver={e => allowDrop(e, `${g.gid}:${i}`)}
                    onDrop={e => onDrop(e, g.gid, i)}>
                    <span className="handle" title="ドラッグで並べ替え・別のプレイリストへ（左の Walkman のプレイリストにも落とせます）">⋮⋮</span>
                    <span className="no">{i + 1}</span>
                    {limits.covers && (
                      <button className="cover small" data-cover-drop={`q:${t.id}`} disabled={busy}
                        title="クリックで画像を選択（画像をドロップしても変更できます）"
                        onClick={async () => {
                          const url = await ChooseCover(`cover:${t.id}`)
                          if (url) updateTrack(t.id, { coverKey: `cover:${t.id}`, coverUrl: url, crop: undefined })
                        }}>
                        {c.url ? <img src={c.url} alt="" /> : <span>♪</span>}
                      </button>
                    )}
                    <div className="qsong-fields">
                      <input className="title-in" value={t.title} placeholder="曲名" onChange={e => updateTrack(t.id, { title: e.target.value })} />
                      <div className="row">
                        <input className="artist-in" value={t.artist} placeholder="アーティスト（空欄は Unknown）"
                          onChange={async e => {
                            const v = e.target.value
                            updateTrack(t.id, { artist: v })
                            updateTrack(t.id, { artistWidth: await ArtistWidth(v) })
                          }} />
                        {limits.artistMax > 0 && <span className={`count ${over ? 'over' : ''}`} title={artistLimitText()}>{t.artistWidth}/{limits.artistMax}</span>}
                        <span className={`badge ${m.conv ? 'conv' : 'pass'}`} title={t.reason}>{m.text}</span>
                        <span className="muted len">{fmtMs(t.durationMs)}</span>
                        {t.state === 'done' && <span className="ok">✓</span>}
                        {t.state === 'error' && <span className="err" title={t.stateMsg}>失敗</span>}
                      </div>
                    </div>
                    <div className="row-actions col">
                      <div className="row-actions">
                        <button className="link" title="上へ" disabled={busy || i === 0}
                          onClick={() => setGroups(gs => moveQTrack(gs, t.id, g.gid, i - 1))}>↑</button>
                        <button className="link" title="下へ" disabled={busy || i === g.tracks.length - 1}
                          onClick={() => setGroups(gs => moveQTrack(gs, t.id, g.gid, i + 2))}>↓</button>
                        <select className="move" value="" disabled={busy} title="別のプレイリストへ"
                          onChange={e => {
                            const v = e.target.value
                            const p = v.startsWith('pl:') ? playlists.find(x => x.uid === Number(v.slice(3))) : undefined
                            setGroups(gs => moveQTrack(gs, t.id, v, -1, p?.name ?? ''))
                          }}>
                          <option value="" disabled>移動…</option>
                          {groups.some(o => o.gid !== g.gid && o.dest === 'new') && <optgroup label="キューの新しいプレイリスト">
                            {groups.filter(o => o.gid !== g.gid && o.dest === 'new').map(o => <option key={o.gid} value={o.gid}>{o.name || '(無題)'}</option>)}
                          </optgroup>}
                          {playlists.length > 0 && <optgroup label="Walkman のプレイリスト">
                            {playlists.filter(p => !(g.dest === 'pl' && g.uid === p.uid)).map(p => <option key={p.uid} value={`pl:${p.uid}`}>{p.name}</option>)}
                          </optgroup>}
                          <option value="__new__">＋ 新しいプレイリスト</option>
                          {g.dest !== 'none' && <option value="__none__">プレイリストに入れない</option>}
                        </select>
                        <button className="link" title="キューから外す" disabled={busy} onClick={() => onRemoveTrack(t)}>✕</button>
                      </div>
                      {limits.covers && c.key && (
                        <button className="link" disabled={busy} title="拡大や位置を変えて、ジャケットにする部分を選びます"
                          onClick={() => setCropFor(t.id)}>ジャケット調整</button>
                      )}
                    </div>
                  </li>
                )
              })}
            </ol>
          </div>
        )
      })}
      {metaGroup && (
        <MetaSearch group={metaGroup} onError={onError}
          onApply={patch => update(metaGroup.gid, patch)} onClose={() => setMetaFor('')} />
      )}
      {cropTrack && (
        <CoverEditor srcKey={trackCover(cropTrack).key} dstKey={`cover:${cropTrack.id}`} initial={cropTrack.crop}
          onError={onError} onClose={() => setCropFor('')}
          onDone={(url, crop) => { updateTrack(cropTrack.id, { coverKey: `cover:${cropTrack.id}`, coverUrl: url, crop }); setCropFor('') }} />
      )}
      <div className="hint muted">曲は ⋮⋮ をドラッグして並べ替えたり、別のプレイリストや左の Walkman のプレイリストへ移したりできます。画像をプレイリストの枠にドロップすると、その全曲のジャケットになります。</div>
    </div>
  )
}
