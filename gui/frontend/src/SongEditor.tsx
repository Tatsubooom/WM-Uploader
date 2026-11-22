import { useEffect, useState } from 'react'
import { ArtistWidth, ClearCover, EditSong, PickImage, RemoveTracks, SetCoverFromFile } from '../wailsjs/go/main/App'
import { core, main } from '../wailsjs/go/models'
import CoverEditor from './CoverEditor'
import { Crop, NAME_MAX, artistLimitText, artistOver, fmtMs, limits } from './util'

type Props = {
  drive: string
  track: core.TrackInfo
  cover: string
  onClose: (changed: boolean, message?: string) => void
  onError: (msg: string) => void
  /** registers the handler for pictures dropped on the editor (window-level file drop) */
  registerCoverDrop: (f: ((path: string) => void) | null) => void
}

/** Edit one song on the player: title, artist, cover; or delete it. Kept in the app until the transfer. */
export default function SongEditor({ drive, track, cover: initialCover, onClose, onError, registerCoverDrop }: Props) {
  const [title, setTitle] = useState(track.title)
  const [artist, setArtist] = useState(track.artist === 'Unknown' ? '' : track.artist)
  const [width, setWidth] = useState(0)
  const [cover, setCover] = useState(initialCover)
  const coverKey = `song:${track.id}`
  const [newCover, setNewCover] = useState(false)
  const [clearCover, setClearCover] = useState(false)
  const [crop, setCrop] = useState<Crop | undefined>()
  const [cropping, setCropping] = useState(false)
  const [saving, setSaving] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)

  useEffect(() => { ArtistWidth(artist).then(setWidth) }, [artist])

  const useImage = async (path: string) => {
    try {
      setCover(await SetCoverFromFile(coverKey, path))
      setNewCover(true)
      setClearCover(false)
      setCrop(undefined)
    } catch (e) {
      onError(String(e))
    }
  }
  useEffect(() => {
    registerCoverDrop(useImage)
    return () => { registerCoverDrop(null); ClearCover(coverKey) }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const save = async () => {
    setSaving(true)
    try {
      await EditSong(drive, main.SongEditRequest.createFrom({
        id: track.id, title, artist, coverKey: newCover && !clearCover ? coverKey : '', clearCover,
      }))
      onClose(true, `「${title}」を変更しました（「Walkman に転送」で書き込みます）`)
    } catch (e) {
      onError(String(e))
      setSaving(false)
    }
  }
  const remove = async () => {
    setSaving(true)
    try {
      await RemoveTracks(drive, [track.id])
      onClose(true, `「${track.title}」を削除しました（「Walkman に転送」で書き込みます）`)
    } catch (e) {
      onError(String(e))
      setSaving(false)
    }
  }

  const titleLen = title.trim().length
  return (
    <div className="modal-bg" onClick={() => !saving && onClose(false)}>
      <div className="modal editor song-editor" onClick={e => e.stopPropagation()}>
        <h3>曲を編集</h3>
        <div className="editor-top">
          {limits.covers ? <div className="editor-cover" data-cover-drop="editor">
            <button className="cover huge" disabled={saving} title="クリックで画像を選択（画像をドロップしても変更できます）"
              onClick={async () => { const p = await PickImage(); if (p) useImage(p) }}>
              {cover && !clearCover ? <img src={cover} alt="" /> : <span>ジャケット<br />なし</span>}
            </button>
            {newCover && !clearCover && <button className="link" disabled={saving} onClick={() => setCropping(true)}>画像を調整</button>}
            {cover && !clearCover && <button className="link" disabled={saving} onClick={() => { setClearCover(true); setNewCover(false) }}>画像を外す</button>}
          </div> : <div className="editor-cover muted small">この機種は<br />ジャケットを<br />表示できません</div>}
          <div className="editor-fields">
            <label>曲名
              <div className="row">
                <input value={title} onChange={e => setTitle(e.target.value)} />
                <span className={`count ${titleLen > NAME_MAX ? 'over' : ''}`}>{titleLen}/{NAME_MAX}</span>
              </div>
            </label>
            <label>アーティスト
              <div className="row">
                <input value={artist} onChange={e => setArtist(e.target.value)} placeholder="Unknown" />
                {limits.artistMax > 0 && <span className={`count ${artistOver(width) ? 'over' : ''}`}>{width}/{limits.artistMax}</span>}
              </div>
            </label>
            <div className="muted small">アーティスト名は{artistLimitText()}。{fmtMs(track.lengthMs)} ・ {track.codec}</div>
          </div>
        </div>
        <div className="modal-actions">
          {confirmDelete ? (
            <>
              <span className="err">この曲を Walkman から削除します（「Walkman に転送」で反映）。</span>
              <div className="spacer" />
              <button className="ghost" disabled={saving} onClick={() => setConfirmDelete(false)}>やめる</button>
              <button className="danger" disabled={saving} onClick={remove}>削除する</button>
            </>
          ) : (
            <>
              <button className="danger" disabled={saving} onClick={() => setConfirmDelete(true)}>曲を削除</button>
              <div className="spacer" />
              <button className="ghost" disabled={saving} onClick={() => onClose(false)}>キャンセル</button>
              <button className="primary" disabled={saving || artistOver(width) || titleLen === 0 || titleLen > NAME_MAX} onClick={save}>{saving ? '保存中…' : '保存'}</button>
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
