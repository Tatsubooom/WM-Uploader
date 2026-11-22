import { useEffect, useState } from 'react'
import { ArtistWidth, ClearCover, EditAlbum, PickImage, RemoveTracks, SetCoverFromFile } from '../wailsjs/go/main/App'
import { core, main } from '../wailsjs/go/models'
import CoverEditor from './CoverEditor'
import { Crop, TRACK_MIME, artistLimitText, artistOver, fmtMs, limits } from './util'

export type DeviceAlbum = { artist: string; album: string; tracks: core.TrackInfo[]; cover: string }

type Props = {
  drive: string
  album: DeviceAlbum
  onClose: (changed: boolean, message?: string) => void
  onError: (msg: string) => void
  /** registers the handler for pictures dropped on the editor (window-level file drop) */
  registerCoverDrop: (f: ((path: string) => void) | null) => void
}

export default function AlbumEditor({ drive, album, onClose, onError, registerCoverDrop }: Props) {
  const [name, setName] = useState(album.album)
  const [artist, setArtist] = useState(album.artist === 'Unknown' ? '' : album.artist)
  const [width, setWidth] = useState(0)
  const [tracks, setTracks] = useState(album.tracks.map(t => ({ id: t.id, title: t.title, lengthMs: t.lengthMs })))
  const [cover, setCover] = useState(album.cover)
  // a new picture is kept in the app under this key (it can be cropped before saving)
  const coverKey = `edit:${album.tracks[0].id}`
  const [newCover, setNewCover] = useState(false)
  const [crop, setCrop] = useState<Crop | undefined>()
  const [cropping, setCropping] = useState(false)
  const [clearCover, setClearCover] = useState(false)
  const [saving, setSaving] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [dragId, setDragId] = useState<number | null>(null)

  useEffect(() => { ArtistWidth(artist).then(setWidth) }, [artist])

  const useImage = async (path: string) => {
    try {
      setCover(await SetCoverFromFile(coverKey, path))
      setNewCover(true)
      setCrop(undefined)
      setClearCover(false)
    } catch (e) {
      onError(String(e))
    }
  }
  useEffect(() => {
    registerCoverDrop(useImage)
    return () => { registerCoverDrop(null); ClearCover(coverKey) }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const move = (from: number, to: number) => setTracks(ts => {
    if (to < 0 || to >= ts.length) return ts
    const n = [...ts]
    const [x] = n.splice(from, 1)
    n.splice(to, 0, x)
    return n
  })

  const save = async () => {
    setSaving(true)
    try {
      await EditAlbum(drive, main.AlbumEditRequest.createFrom({
        tracks: tracks.map(t => ({ id: t.id, title: t.title })), album: name, artist,
        coverKey: newCover && !clearCover ? coverKey : '', clearCover,
      }))
      onClose(true, `「${name || 'Unknown Album'}」の変更を反映待ちにしました`)
    } catch (e) {
      onError(String(e))
      setSaving(false)
    }
  }

  const remove = async () => {
    setSaving(true)
    try {
      await RemoveTracks(drive, tracks.map(t => t.id))
      onClose(true, `「${album.album || 'Unknown Album'}」（${tracks.length} 曲）を削除待ちにしました`)
    } catch (e) {
      onError(String(e))
      setSaving(false)
    }
  }

  return (
    <div className="modal-bg" onClick={() => !saving && onClose(false)}>
      <div className="modal editor" onClick={e => e.stopPropagation()}>
        <h3>アルバムを編集</h3>
        <div className="editor-top">
          {limits.covers ? <div className="editor-cover" data-cover-drop="editor">
            <button className="cover huge" disabled={saving} title="クリックで画像を選択（画像をドロップしても変更できます）"
              onClick={async () => { const p = await PickImage(); if (p) useImage(p) }}>
              {cover && !clearCover ? <img src={cover} alt="" /> : <span>ジャケット<br />なし</span>}
            </button>
            {newCover && !clearCover && (
              <button className="link" disabled={saving} onClick={() => setCropping(true)}>画像を調整</button>
            )}
            {(cover && !clearCover) && (
              <button className="link" disabled={saving} onClick={() => { setClearCover(true); setNewCover(false) }}>画像を外す</button>
            )}
          </div> : <div className="editor-cover muted small">この機種は<br />ジャケットを<br />表示できません</div>}
          <div className="editor-fields">
            <label>アルバム名<input value={name} onChange={e => setName(e.target.value)} placeholder="Unknown Album" /></label>
            <label>アーティスト
              <div className="row">
                <input value={artist} onChange={e => setArtist(e.target.value)} placeholder="Unknown" />
                {limits.artistMax > 0 && <span className={`count ${artistOver(width) ? 'over' : ''}`}>{width}/{limits.artistMax}</span>}
              </div>
            </label>
            <div className="muted small">アーティスト名は{artistLimitText()}{limits.artistMax > 0 ? '（Walkman の再生画面の幅）' : ''}。</div>
          </div>
        </div>
        <div className="muted small">曲順（ドラッグか ↑↓ で並べ替え。この順番が曲番号になります）</div>
        <ol className="qtracks editor-tracks">
          {tracks.map((t, i) => (
            <li key={t.id} className="qtrack" draggable={!saving}
              onDragStart={e => { e.dataTransfer.setData(TRACK_MIME, String(t.id)); setDragId(t.id) }}
              onDragOver={e => { if (dragId !== null) e.preventDefault() }}
              onDrop={e => {
                e.preventDefault()
                if (dragId === null) return
                move(tracks.findIndex(x => x.id === dragId), i)
                setDragId(null)
              }}>
              <span className="handle">⋮⋮</span>
              <span className="no">{i + 1}</span>
              <input className="title-in" value={t.title}
                onChange={e => setTracks(ts => ts.map(x => (x.id === t.id ? { ...x, title: e.target.value } : x)))} />
              <span className="muted len">{fmtMs(t.lengthMs)}</span>
              <div className="row-actions">
                <button className="link" disabled={saving || i === 0} onClick={() => move(i, i - 1)}>↑</button>
                <button className="link" disabled={saving || i === tracks.length - 1} onClick={() => move(i, i + 1)}>↓</button>
              </div>
            </li>
          ))}
        </ol>
        <div className="modal-actions">
          {confirmDelete ? (
            <>
              <span className="err">このアルバムの {tracks.length} 曲を削除します（「Walkman に転送」で反映）。</span>
              <div className="spacer" />
              <button className="ghost" disabled={saving} onClick={() => setConfirmDelete(false)}>やめる</button>
              <button className="danger" disabled={saving} onClick={remove}>削除する</button>
            </>
          ) : (
            <>
              <button className="danger" disabled={saving} onClick={() => setConfirmDelete(true)}>アルバムを削除</button>
              <div className="spacer" />
              <button className="ghost" disabled={saving} onClick={() => onClose(false)}>キャンセル</button>
              <button className="primary" disabled={saving || artistOver(width)} onClick={save}>{saving ? '保存中…' : '保存'}</button>
            </>
          )}
        </div>
        <div className="muted small">保存しても、すぐには Walkman に書き込みません。「Walkman に転送」を押したときに、ほかの変更とまとめて書き込みます。</div>
      </div>
      {cropping && (
        <CoverEditor srcKey={coverKey} dstKey={coverKey} initial={crop} onError={onError} onClose={() => setCropping(false)}
          onDone={(url, c) => { setCover(url); setCrop(c); setCropping(false) }} />
      )}
    </div>
  )
}
