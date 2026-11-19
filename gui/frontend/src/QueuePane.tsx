import { useState } from 'react'
import { ArtistWidth, ChooseCover } from '../wailsjs/go/main/App'
import MetaSearch from './MetaSearch'
import { QAlbum, artistLimitText, artistOver, limits, QTrack, TRACK_MIME, albumCover, fmtMs, modeLabel, newGid } from './util'

type Props = {
  albums: QAlbum[]
  setAlbums: (f: (a: QAlbum[]) => QAlbum[]) => void
  busy: boolean
  dragging: boolean
  onRemoveTrack: (t: QTrack) => void
  onError: (msg: string) => void
}

/** Moves track `id` to album `toGid` before index `toIndex` (end when -1); empty albums disappear. */
function moveTrack(albums: QAlbum[], id: string, toGid: string, toIndex: number): QAlbum[] {
  let moving: QTrack | undefined
  let fromGid = ''
  let fromIndex = -1
  const out = albums.map(a => {
    const i = a.tracks.findIndex(t => t.id === id)
    if (i < 0) return a
    moving = a.tracks[i]
    fromGid = a.gid
    fromIndex = i
    return { ...a, tracks: a.tracks.filter(t => t.id !== id) }
  })
  if (!moving) return albums
  if (toGid === '__new__') {
    out.push({
      gid: newGid(), key: `manual|${moving.id}`, name: moving.title, artist: '', artistWidth: 0,
      coverKey: '', coverUrl: '', tracks: [moving],
    })
  } else {
    const dst = out.find(a => a.gid === toGid)
    if (!dst) return albums
    let idx = toIndex < 0 ? dst.tracks.length : toIndex
    if (fromGid === toGid && fromIndex < idx) idx-- // the track was removed above its target
    dst.tracks = [...dst.tracks.slice(0, idx), moving, ...dst.tracks.slice(idx)]
  }
  return out.filter(a => a.tracks.length > 0)
}

export default function QueuePane({ albums, setAlbums, busy, dragging, onRemoveTrack, onError }: Props) {
  const [dropTarget, setDropTarget] = useState<string>('') // "gid:index"
  const [metaFor, setMetaFor] = useState('') // gid of the album being looked up
  const update = (gid: string, patch: Partial<QAlbum>) =>
    setAlbums(as => as.map(a => (a.gid === gid ? { ...a, ...patch } : a)))
  const updateTrack = (id: string, patch: Partial<QTrack>) =>
    setAlbums(as => as.map(a => ({ ...a, tracks: a.tracks.map(t => (t.id === id ? { ...t, ...patch } as QTrack : t)) })))

  const onDrop = (e: React.DragEvent, gid: string, index: number) => {
    const id = e.dataTransfer.getData(TRACK_MIME)
    setDropTarget('')
    if (!id) return
    e.preventDefault()
    e.stopPropagation()
    setAlbums(as => moveTrack(as, id, gid, index))
  }
  const allowDrop = (e: React.DragEvent, target: string) => {
    if (!e.dataTransfer.types.includes(TRACK_MIME)) return
    e.preventDefault()
    e.stopPropagation()
    setDropTarget(target)
  }

  if (albums.length === 0) {
    return (
      <div className="scroll">
        <div className={`dropzone ${dragging ? 'active' : ''}`}>
          <div className="big">ここに曲やフォルダをドロップ</div>
          <div className="muted">フォルダは 1 つのアルバムに、バラの曲はタグのアルバム名ごとにまとまります。</div>
          <div className="muted">{limits.aac
            ? 'YouTube の m4a（AAC）と 44.1kHz の MP3 はそのまま、それ以外は AAC 320kbps に変換して転送します。'
            : '44.1kHz の MP3 はそのまま、それ以外（AAC を含む）は MP3 320kbps に変換して転送します。この機種は AAC を転送しません。'}</div>
          <div className="muted">{limits.covers
            ? 'ジャケットは埋め込み画像・同名の画像・cover.jpg を自動で使います。画像をアルバムにドロップすると差し替えられます。'
            : 'この機種はジャケットを表示できないので、画像は転送しません。'}</div>
        </div>
      </div>
    )
  }

  return (
    <div className="scroll">
      {albums.map(al => {
        const cover = albumCover(al)
        const ms = al.tracks.reduce((s, t) => s + t.durationMs, 0)
        const over = artistOver(al.artistWidth)
        return (
          <div className="qalbum" key={al.gid} data-cover-drop={`album:${al.gid}`}>
            <div className="qalbum-head">
              <button className="cover big" disabled={busy || !limits.covers}
                title={limits.covers ? 'クリックで画像を選択（画像をドロップしても変更できます）' : 'この機種はジャケットを表示できないので、画像は転送しません'}
                onClick={async () => {
                  const url = await ChooseCover(`album:${al.gid}`)
                  if (url) update(al.gid, { coverKey: `album:${al.gid}`, coverUrl: url })
                }}>
                {cover.url ? <img src={cover.url} alt="" /> : <span>ジャケット<br />なし</span>}
              </button>
              <div className="qalbum-fields">
                <input className="album-name" value={al.name} placeholder="アルバム名"
                  onChange={e => update(al.gid, { name: e.target.value })} />
                <div className="row">
                  <input value={al.artist} placeholder="アーティスト（空欄は Unknown）"
                    onChange={async e => {
                      const v = e.target.value
                      update(al.gid, { artist: v })
                      update(al.gid, { artistWidth: await ArtistWidth(v) })
                    }} />
                  {limits.artistMax > 0 && <span className={`count ${over ? 'over' : ''}`} title={artistLimitText()}>{al.artistWidth}/{limits.artistMax}</span>}
                </div>
                <div className="row muted small">
                  <span>{al.tracks.length} 曲・{fmtMs(ms)}</span>
                  {al.coverKey && <button className="link" onClick={() => update(al.gid, { coverKey: '', coverUrl: '' })}>画像を元に戻す</button>}
                  <div className="spacer" />
                  <button className="link" disabled={busy} title="MusicBrainz でアルバム名・曲名・曲順・ジャケットを探す"
                    onClick={() => setMetaFor(al.gid)}>曲情報を検索</button>
                  <button className="link" disabled={busy} onClick={() => al.tracks.forEach(onRemoveTrack)}>アルバムをキューから外す</button>
                </div>
              </div>
            </div>
            <ol className="qtracks"
              onDragOver={e => allowDrop(e, `${al.gid}:-1`)}
              onDragLeave={() => setDropTarget('')}
              onDrop={e => onDrop(e, al.gid, -1)}>
              {al.tracks.map((t, i) => {
                const m = modeLabel(t)
                return (
                  <li key={t.id}
                    className={`qtrack ${t.state ?? ''} ${dropTarget === `${al.gid}:${i}` ? 'drop-before' : ''}`}
                    draggable={!busy}
                    onDragStart={e => { e.dataTransfer.setData(TRACK_MIME, t.id); e.dataTransfer.effectAllowed = 'move' }}
                    onDragOver={e => allowDrop(e, `${al.gid}:${i}`)}
                    onDrop={e => onDrop(e, al.gid, i)}>
                    <span className="handle" title="ドラッグで並べ替え・別のアルバムへ移動">⋮⋮</span>
                    <span className="no">{i + 1}</span>
                    <input className="title-in" value={t.title} onChange={e => updateTrack(t.id, { title: e.target.value })} />
                    <span className={`badge ${m.conv ? 'conv' : 'pass'}`} title={t.reason}>{m.text}</span>
                    <span className="muted len">{fmtMs(t.durationMs)}</span>
                    {t.state === 'done' && <span className="ok">✓</span>}
                    {t.state === 'error' && <span className="err" title={t.stateMsg}>失敗</span>}
                    <div className="row-actions">
                      <button className="link" title="上へ" disabled={busy || i === 0}
                        onClick={() => setAlbums(as => moveTrack(as, t.id, al.gid, i - 1))}>↑</button>
                      <button className="link" title="下へ" disabled={busy || i === al.tracks.length - 1}
                        onClick={() => setAlbums(as => moveTrack(as, t.id, al.gid, i + 2))}>↓</button>
                      <select className="move" value="" disabled={busy} title="別のアルバムへ移動"
                        onChange={e => setAlbums(as => moveTrack(as, t.id, e.target.value, -1))}>
                        <option value="" disabled>移動…</option>
                        {albums.filter(o => o.gid !== al.gid).map(o => <option key={o.gid} value={o.gid}>{o.name || '(無題)'}</option>)}
                        <option value="__new__">＋ 新しいアルバム</option>
                      </select>
                      <button className="link" title="キューから外す" disabled={busy} onClick={() => onRemoveTrack(t)}>✕</button>
                    </div>
                  </li>
                )
              })}
            </ol>
          </div>
        )
      })}
      {metaFor && albums.some(a => a.gid === metaFor) && (
        <MetaSearch album={albums.find(a => a.gid === metaFor)!} onError={onError}
          onApply={patch => update(metaFor, patch)} onClose={() => setMetaFor('')} />
      )}
      <div className="hint muted">曲は ⋮⋮ をドラッグして並べ替えたり、別のアルバムへ移したりできます。並び順が曲番号になります。</div>
    </div>
  )
}
