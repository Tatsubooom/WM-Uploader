import { useEffect, useRef, useState } from 'react'
import { CoverSource, CropCover } from '../wailsjs/go/main/App'
import { main } from '../wailsjs/go/models'
import { Crop } from './util'

type Props = {
  /** cover to crop from (its uncropped original is used when the app has it) */
  srcKey: string
  /** cover key to store the result under */
  dstKey: string
  initial?: Crop
  onDone: (url: string, crop: Crop) => void
  onClose: () => void
  onError: (msg: string) => void
}

const VIEW = 320 // size of the square viewport in CSS pixels
const MAX_ZOOM = 8
const MIN_ZOOM = 0.1 // zoomed out: the picture is shown whole on black

/** Choose the square part of a picture (zoom and position) that becomes the cover. */
export default function CoverEditor({ srcKey, dstKey, initial, onDone, onClose, onError }: Props) {
  const [img, setImg] = useState<main.CoverImage | null>(null)
  // the square in pixels of the original picture
  const [side, setSide] = useState(0)
  const [cx, setCx] = useState(0)
  const [cy, setCy] = useState(0)
  const [saving, setSaving] = useState(false)
  const drag = useRef<{ x: number; y: number; cx: number; cy: number } | null>(null)

  useEffect(() => {
    CoverSource(srcKey).then(im => {
      setImg(im)
      const full = Math.min(im.width, im.height)
      const s = initial && initial.side <= full / MIN_ZOOM ? initial.side : full
      setSide(s)
      setCx(initial ? initial.x + s / 2 : im.width / 2)
      setCy(initial ? initial.y + s / 2 : im.height / 2)
    }).catch(e => { onError(String(e)); onClose() })
  }, [srcKey]) // eslint-disable-line react-hooks/exhaustive-deps

  if (!img) return <div className="modal-bg"><div className="modal"><p className="muted">画像を読み込み中…</p></div></div>

  const full = Math.min(img.width, img.height)
  const minSide = Math.max(16, full / MAX_ZOOM)
  // a square smaller than the picture stays inside it; a larger one keeps the picture inside
  const clampC = (c: number, s: number, len: number) =>
    s <= len ? Math.min(Math.max(c, s / 2), len - s / 2) : Math.min(Math.max(c, len - s / 2), s / 2)
  const setView = (s: number, x: number, y: number) => {
    const ns = Math.min(Math.max(s, minSide), full / MIN_ZOOM)
    setSide(ns)
    setCx(clampC(x, ns, img.width))
    setCy(clampC(y, ns, img.height))
  }
  const scale = VIEW / side // CSS pixels per picture pixel
  const zoom = full / side

  const save = async () => {
    setSaving(true)
    const crop = { x: Math.round(cx - side / 2), y: Math.round(cy - side / 2), side: Math.round(side) }
    try {
      onDone(await CropCover(srcKey, dstKey, crop.x, crop.y, crop.side), crop)
    } catch (e) {
      onError(String(e))
      setSaving(false)
    }
  }

  return (
    <div className="modal-bg" onClick={e => { e.stopPropagation(); if (!saving) onClose() }}>
      <div className="modal crop" onClick={e => e.stopPropagation()}>
        <h3>ジャケットを調整</h3>
        <p className="muted small">ドラッグで位置を、スライダーかホイールで拡大率を変えます。枠の中がジャケットになります。1 倍より小さくすると画像全体が入り、余白は黒になります。</p>
        <div className="crop-view" style={{ width: VIEW, height: VIEW }}
          onPointerDown={e => {
            (e.target as HTMLElement).setPointerCapture(e.pointerId)
            drag.current = { x: e.clientX, y: e.clientY, cx, cy }
          }}
          onPointerMove={e => {
            const d = drag.current
            if (!d) return
            setView(side, d.cx - (e.clientX - d.x) / scale, d.cy - (e.clientY - d.y) / scale)
          }}
          onPointerUp={() => { drag.current = null }}
          onWheel={e => setView(side * (e.deltaY > 0 ? 1.1 : 1 / 1.1), cx, cy)}>
          <img src={img.url} alt="" draggable={false} style={{
            width: img.width * scale, height: img.height * scale,
            transform: `translate(${(side / 2 - cx) * scale}px, ${(side / 2 - cy) * scale}px)`,
          }} />
        </div>
        <div className="crop-controls">
          <span className="muted small">拡大</span>
          <input type="range" min={Math.log(MIN_ZOOM)} max={Math.log(MAX_ZOOM)} step={0.01} value={Math.log(zoom)}
            onChange={e => setView(full / Math.exp(Number(e.target.value)), cx, cy)} />
          <span className="muted small count">{zoom < 1 ? zoom.toFixed(2) : zoom.toFixed(1)}×</span>
          <button className="link" title="画像全体が入る大きさ（余白は黒）"
            onClick={() => setView(Math.max(img.width, img.height), img.width / 2, img.height / 2)}>全体</button>
          <button className="link" onClick={() => setView(full, img.width / 2, img.height / 2)}>元に戻す</button>
        </div>
        <div className="modal-actions">
          <span className="muted small">元の画像 {img.width}×{img.height}</span>
          <div className="spacer" />
          <button className="ghost" disabled={saving} onClick={onClose}>キャンセル</button>
          <button className="primary" disabled={saving} onClick={save}>{saving ? '作成中…' : 'このジャケットにする'}</button>
        </div>
      </div>
    </div>
  )
}
