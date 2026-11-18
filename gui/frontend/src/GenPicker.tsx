import { useEffect, useState } from 'react'
import { GenChoices } from '../wailsjs/go/main/App'
import { core, main } from '../wailsjs/go/models'

const SOURCE: Record<string, string> = {
  user: '手動で選択した世代',
  usb: 'USB の製品 ID から判定',
  key: '鍵ファイル（DvID.DAT）があるため第3世代と判定',
  db: 'SonicStage 形式のデータベースから判定',
  '': '自動では判定できませんでした',
}

const hex = (n: number) => n.toString(16).toUpperCase().padStart(4, '0')

export function modelLabel(id: core.Identity) {
  return `${id.model || '機種不明'}・${id.gen ? `第${id.gen}世代` : '世代不明'}`
}

export function modelTitle(id: core.Identity) {
  const usb = id.pid ? `\nUSB ${hex(id.vid)}:${hex(id.pid)} ${id.usb}` : ''
  return `${SOURCE[id.source] ?? ''}${usb}\nクリックで世代を変更`
}

type Props = {
  lib: main.LibraryView
  onPick: (gen: number) => void
  onClose?: () => void // set when shown as a dialog
  busy: boolean
}

/** Lets the user choose the player's generation (remembered per player). */
export default function GenPicker({ lib, onPick, onClose, busy }: Props) {
  const [choices, setChoices] = useState<main.GenChoice[]>([])
  useEffect(() => { GenChoices().then(setChoices) }, [])
  const id = lib.identity
  const body = (
    <div className="gen-picker">
      <h3>{onClose ? 'Walkman の世代を変更' : 'この Walkman の世代を選んでください'}</h3>
      <p className="muted">
        {modelLabel(id)}（{SOURCE[id.source] ?? ''}{id.pid ? `、USB ${hex(id.vid)}:${hex(id.pid)}` : ''}）
      </p>
      {lib.genError && <p className="err">{lib.genError}</p>}
      <p className="muted small">
        世代によってデータベースの形式と使える機能が変わります。違う世代を選ぶと曲が再生されないことがあります（書き込む前に自動でバックアップします）。選んだ世代はこの Walkman 用に記憶します。
      </p>
      <div className="gen-list">
        {choices.map(c => (
          <button key={c.gen} className={`gen-choice ${id.gen === c.gen ? 'on' : ''}`} disabled={busy} onClick={() => onPick(c.gen)}>
            <b>第{c.gen}世代</b>
            <span>{c.examples}</span>
            <span className="muted small">{c.features}</span>
          </button>
        ))}
      </div>
      <p className="muted small">第3世代以前（NW-HD3/HD5、NW-E10x〜E5xx など）は、転送に暗号化が必要なため対応していません。</p>
      <div className="modal-actions">
        {id.source === 'user' && <button className="link" disabled={busy} onClick={() => onPick(0)}>自動判定に戻す</button>}
        <div className="spacer" />
        {onClose && <button className="ghost" onClick={onClose}>閉じる</button>}
      </div>
    </div>
  )
  if (!onClose) return <div className="scroll">{body}</div>
  return (
    <div className="modal-bg" onClick={onClose}>
      <div className="modal editor" onClick={e => e.stopPropagation()}>{body}</div>
    </div>
  )
}
