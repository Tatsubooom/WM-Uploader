import { useState } from 'react'
import { ArtistWidth, ChooseCover } from '../wailsjs/go/main/App'
import { DeviceAlbum } from './AlbumEditor'
import CoverEditor from './CoverEditor'
import MetaSearch from './MetaSearch'
import {
  QAlbum, Target, artistLimitText, artistOver, limits, QTrack, TRACK_MIME, albumCover, fmtMs, modeLabel, newGid,
} from './util'

type Props = {
  albums: QAlbum[]
  setAlbums: (f: (a: QAlbum[]) => QAlbum[]) => void
  /** albums on the player (as edited in the app), offered as destinations */
  devAlbums: DeviceAlbum[]
  busy: boolean
  dragging: boolean
  onRemoveTrack: (t: QTrack) => void
  onError: (msg: string) => void
}

/** The album on the player that holds the target's track, if it is still there. */
export function findDevAlbum(devAlbums: DeviceAlbum[], t: Target | undefined) {
  return t ? devAlbums.find(a => a.tracks.some(x => x.id === t.id)) : undefined
}

/** Where a queue album goes: the album on the player it is added to (current name), or itself. */
export function resolveTarget(a: QAlbum, devAlbums: DeviceAlbum[]) {
  const d = findDevAlbum(devAlbums, a.target)
  if (!a.target) return null
  return {
    album: d ? d.album : a.target.album,
    artist: d ? d.artist : a.target.artist,
    /** track numbers continue after the album's last track */
    offset: d ? Math.max(0, ...d.tracks.map(t => t.trackNo)) : 0,
    dev: d,
  }
}

const devTarget = (d: DeviceAlbum): Target => ({ id: d.tracks[0].id, album: d.album, artist: d.artist })

/**
 * Moves track `id` to album `toGid` before index `toIndex` (end when -1); empty albums disappear.
 * toGid "__new__" makes a new album; "dev:<track ID>" the queue album that goes into that album on the player.
 */
export function moveTrack(albums: QAlbum[], id: string, toGid: string, toIndex: number, devAlbums: DeviceAlbum[] = []): QAlbum[] {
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
  if (toGid.startsWith('dev:')) {
    const d = devAlbums.find(x => x.tracks.some(t => t.id === Number(toGid.slice(4))))
    if (!d) return albums
    const existing = out.find(a => findDevAlbum(devAlbums, a.target) === d)
    if (existing) toGid = existing.gid
    else {
      out.push({
        gid: newGid(), key: `dev|${d.tracks[0].id}`, name: d.album, artist: d.artist, artistWidth: 0,
        coverKey: '', coverUrl: '', tracks: [moving], target: devTarget(d),
      })
      return out.filter(a => a.tracks.length > 0)
    }
  }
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

/** Sends a whole queue album into an album on the player ("" = back to a new album); merges with another queue album going there. */
function setAlbumTarget(albums: QAlbum[], gid: string, dev: DeviceAlbum | undefined, devAlbums: DeviceAlbum[]): QAlbum[] {
  const al = albums.find(a => a.gid === gid)
  if (!al) return albums
  if (!dev) {
    const t = al.target
    return albums.map(a => (a.gid === gid ? { ...a, target: undefined, name: t?.album ?? a.name, artist: t?.artist ?? a.artist } : a))
  }
  const other = albums.find(a => a.gid !== gid && findDevAlbum(devAlbums, a.target) === dev)
  if (other) {
    return albums.filter(a => a.gid !== gid).map(a => (a.gid === other.gid ? { ...a, tracks: [...a.tracks, ...al.tracks] } : a))
  }
  return albums.map(a => (a.gid === gid ? { ...a, target: devTarget(dev) } : a))
}

export default function QueuePane({ albums, setAlbums, devAlbums, busy, dragging, onRemoveTrack, onError }: Props) {
  const [dropTarget, setDropTarget] = useState<string>('') // "gid:index"
  const [metaFor, setMetaFor] = useState('') // gid of the album being looked up
  const [cropFor, setCropFor] = useState('') // gid of the album whose cover is being cropped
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
          <div className="muted">Walkman にあるアルバムに足すときは、左のアルバムへドロップするか、「追加先」で選んでください。</div>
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

  const cropAlbum = albums.find(a => a.gid === cropFor)
  return (
    <div className="scroll">
      {albums.map(al => {
        const tgt = resolveTarget(al, devAlbums)
        const ownCover = albumCover(al)
        const coverUrl = tgt ? (tgt.dev?.cover || ownCover.url) : ownCover.url
        const ms = al.tracks.reduce((s, t) => s + t.durationMs, 0)
        const over = !tgt && artistOver(al.artistWidth)
        const offset = tgt?.offset ?? 0
        const devKey = tgt?.dev ? String(tgt.dev.tracks[0].id) : ''
        return (
          <div className={`qalbum ${tgt ? 'into-dev' : ''}`} key={al.gid} data-cover-drop={tgt ? undefined : `album:${al.gid}`}>
            <div className="qalbum-head">
              <button className="cover big" disabled={busy || !limits.covers || !!tgt}
                title={tgt ? 'Walkman のアルバムのジャケットを使います（変えるときは左のアルバムの「編集」から）'
                  : limits.covers ? 'クリックで画像を選択（画像をドロップしても変更できます）' : 'この機種はジャケットを表示できないので、画像は転送しません'}
                onClick={async () => {
                  const url = await ChooseCover(`album:${al.gid}`)
                  if (url) update(al.gid, { coverKey: `album:${al.gid}`, coverUrl: url, crop: undefined })
                }}>
                {coverUrl ? <img src={coverUrl} alt="" /> : <span>ジャケット<br />なし</span>}
              </button>
              <div className="qalbum-fields">
                <div className="row">
                  <select className="target" value={devKey} disabled={busy}
                    title="Walkman にあるアルバムに足すか、新しいアルバムとして転送するか"
                    onChange={e => {
                      const d = devAlbums.find(x => String(x.tracks[0].id) === e.target.value)
                      setAlbums(as => setAlbumTarget(as, al.gid, d, devAlbums))
                    }}>
                    <option value="">新しいアルバムとして転送</option>
                    {devAlbums.length > 0 && <optgroup label="Walkman のアルバムに追加">
                      {devAlbums.map(d => <option key={d.tracks[0].id} value={d.tracks[0].id}>{d.album || 'Unknown Album'}（{d.artist}）</option>)}
                    </optgroup>}
                  </select>
                </div>
                {tgt ? (
                  <div className="dev-target">
                    <div className="album-name">{tgt.album || 'Unknown Album'}</div>
                    <div className="muted small">{tgt.artist} ・ Walkman の {tgt.dev ? `${tgt.dev.tracks.length} 曲の後ろに追加` : 'アルバム（見つからないので同じ名前で新しく作ります）'}</div>
                  </div>
                ) : (
                  <>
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
                  </>
                )}
                <div className="row muted small">
                  <span>{al.tracks.length} 曲・{fmtMs(ms)}</span>
                  {!tgt && limits.covers && ownCover.key && (
                    <button className="link" disabled={busy} title="拡大や位置を変えて、ジャケットにする部分を選びます"
                      onClick={() => setCropFor(al.gid)}>ジャケットを調整</button>
                  )}
                  {!tgt && al.coverKey && <button className="link" onClick={() => update(al.gid, { coverKey: '', coverUrl: '', crop: undefined })}>画像を元に戻す</button>}
                  <div className="spacer" />
                  {!tgt && <button className="link" disabled={busy} title="MusicBrainz でアルバム名・曲名・曲順・ジャケットを探す"
                    onClick={() => setMetaFor(al.gid)}>曲情報を検索</button>}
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
                    <span className="handle" title="ドラッグで並べ替え・別のアルバムへ移動（左の Walkman のアルバムにも落とせます）">⋮⋮</span>
                    <span className="no">{offset + i + 1}</span>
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
                        onChange={e => setAlbums(as => moveTrack(as, t.id, e.target.value, -1, devAlbums))}>
                        <option value="" disabled>移動…</option>
                        {albums.some(o => o.gid !== al.gid) && <optgroup label="キューのアルバム">
                          {albums.filter(o => o.gid !== al.gid).map(o => {
                            const ot = resolveTarget(o, devAlbums)
                            return <option key={o.gid} value={o.gid}>{(ot ? ot.album : o.name) || '(無題)'}{ot ? '（Walkman）' : ''}</option>
                          })}
                        </optgroup>}
                        {devAlbums.length > 0 && <optgroup label="Walkman のアルバム">
                          {devAlbums.filter(d => d !== tgt?.dev).map(d => (
                            <option key={d.tracks[0].id} value={`dev:${d.tracks[0].id}`}>{d.album || 'Unknown Album'}（{d.artist}）</option>
                          ))}
                        </optgroup>}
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
      {cropAlbum && (
        <CoverEditor srcKey={albumCover(cropAlbum).key} dstKey={`album:${cropAlbum.gid}`} initial={cropAlbum.crop}
          onError={onError} onClose={() => setCropFor('')}
          onDone={(url, crop) => { update(cropAlbum.gid, { coverKey: `album:${cropAlbum.gid}`, coverUrl: url, crop }); setCropFor('') }} />
      )}
      <div className="hint muted">曲は ⋮⋮ をドラッグして並べ替えたり、別のアルバムや左の Walkman のアルバムへ移したりできます。並び順が曲番号になります。</div>
    </div>
  )
}
