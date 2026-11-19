import { useState } from 'react'
import { core, main } from '../wailsjs/go/models'
import { DEV_TRACK_MIME } from './LibraryPane'
import { fmtMs } from './util'

/** Operations on the device's playlists. Each one rewrites the DB (after a backup). */
export type PlaylistOps = {
  create: (name: string, ids: number[]) => Promise<boolean>
  rename: (i: number, name: string) => Promise<boolean>
  remove: (i: number) => Promise<boolean>
  add: (i: number, ids: number[]) => Promise<boolean>
  setTracks: (i: number, ids: number[]) => Promise<boolean>
  move: (i: number, to: number) => Promise<boolean>
}

type Props = {
  lib: main.LibraryView | null
  ops: PlaylistOps
  busy: boolean
}

// NW-S706F stores 61 UTF-16 code units per name
export const PLAYLIST_NAME_MAX = 61
const units = (s: string) => s.length

export default function PlaylistPane({ lib, ops, busy }: Props) {
  const [newName, setNewName] = useState('')
  const [open, setOpen] = useState<Set<number>>(new Set())
  const [renaming, setRenaming] = useState<{ i: number; name: string } | null>(null)
  const [confirmDel, setConfirmDel] = useState<core.PlaylistInfo | null>(null)
  const [over, setOver] = useState(-1)
  const [dragPl, setDragPl] = useState(-1)
  const byId = new Map((lib?.tracks ?? []).map(t => [t.id, t]))
  const pls = lib?.playlists ?? []

  const toggle = (i: number) => setOpen(s => {
    const n = new Set(s)
    n.has(i) ? n.delete(i) : n.add(i)
    return n
  })
  const create = async () => {
    if (await ops.create(newName, [])) {
      setNewName('')
      setOpen(s => new Set(s).add(pls.length))
    }
  }
  const moveTrack = (p: core.PlaylistInfo, from: number, to: number) => {
    if (to < 0 || to >= p.tracks.length) return
    const ids = [...p.tracks]
    const [x] = ids.splice(from, 1)
    ids.splice(to, 0, x)
    ops.setTracks(p.index, ids)
  }

  if (!lib) return <div className="scroll"><div className="empty">Walkman をつなぐと、ここにプレイリストが表示されます</div></div>
  const nameLen = units(newName.trim())
  return (
    <div className="scroll">
      <div className="pl-new">
        <input placeholder="新しいプレイリストの名前" value={newName} maxLength={80}
          onChange={e => setNewName(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter' && nameLen > 0 && nameLen <= PLAYLIST_NAME_MAX && !busy) create() }} />
        <span className={`count ${nameLen > PLAYLIST_NAME_MAX ? 'over' : ''}`}>{nameLen}/{PLAYLIST_NAME_MAX}</span>
        <button className="primary" disabled={busy || nameLen === 0 || nameLen > PLAYLIST_NAME_MAX} onClick={create}>作成</button>
      </div>
      {pls.length === 0 && <div className="empty">プレイリストはありません。<br />「アルバム」タブで曲にチェックを入れて「プレイリストに追加」を選ぶか、ここで作ってから曲をドラッグしてください。</div>}
      {pls.map(p => {
        const isOpen = open.has(p.index)
        return (
          <div key={p.index} className={`album playlist ${over === p.index ? 'drop-into' : ''}`}
            draggable={!busy && !renaming}
            onDragStart={e => { setDragPl(p.index); e.dataTransfer.setData('application/x-wmu-playlist', String(p.index)) }}
            onDragEnd={() => setDragPl(-1)}
            onDragOver={e => {
              const t = e.dataTransfer.types
              if (!t.includes(DEV_TRACK_MIME) && !(t.includes('application/x-wmu-playlist') && dragPl !== p.index)) return
              e.preventDefault()
              setOver(p.index)
            }}
            onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver(-1) }}
            onDrop={e => {
              setOver(-1)
              const tr = e.dataTransfer.getData(DEV_TRACK_MIME)
              const pl = e.dataTransfer.getData('application/x-wmu-playlist')
              e.preventDefault()
              if (tr) ops.add(p.index, tr.split(',').map(Number))
              else if (pl !== '' && Number(pl) !== p.index) ops.move(Number(pl), p.index)
            }}>
            <div className="album-head">
              <button className="ghost small-btn chevron" onClick={() => toggle(p.index)} title={isOpen ? '閉じる' : '開く'}>
                {isOpen ? '▾' : '▸'}
              </button>
              <div className="album-meta" onDoubleClick={() => setRenaming({ i: p.index, name: p.name })}>
                {renaming?.i === p.index ? (
                  <input autoFocus value={renaming.name} maxLength={80}
                    onChange={e => setRenaming({ i: p.index, name: e.target.value })}
                    onKeyDown={async e => {
                      if (e.key === 'Escape') setRenaming(null)
                      if (e.key === 'Enter') {
                        const n = renaming.name.trim()
                        if (n === p.name || (n && units(n) <= PLAYLIST_NAME_MAX && await ops.rename(p.index, n))) setRenaming(null)
                      }
                    }}
                    onBlur={() => setRenaming(null)} />
                ) : (
                  <div className="album-title">{p.name}</div>
                )}
                <div className="muted">{p.tracks.length} 曲 ・ {fmtMs(p.lengthMs)}{p.tracks.length === 0 ? ' ・ 本体には表示されません' : ''}</div>
              </div>
              <button className="ghost small-btn" disabled={busy} onClick={() => setRenaming({ i: p.index, name: p.name })}>名前</button>
              <button className="ghost small-btn" disabled={busy} onClick={() => setConfirmDel(p)}>削除</button>
            </div>
            {isOpen && p.tracks.length === 0 && <div className="muted pl-empty">空のプレイリストは Walkman には表示されません。「アルバム」タブから曲をドラッグして追加できます</div>}
            {isOpen && p.tracks.map((id, j) => {
              const t = byId.get(id)
              return (
                <div className="track" key={id}>
                  <span className="no">{j + 1}</span>
                  <span className="title">{t?.title ?? `#${id}`}<span className="muted"> ・ {t?.artist}</span></span>
                  <span className="muted len">{t ? fmtMs(t.lengthMs) : ''}</span>
                  <button className="ghost icon-btn" disabled={busy || j === 0} title="上へ" onClick={() => moveTrack(p, j, j - 1)}>↑</button>
                  <button className="ghost icon-btn" disabled={busy || j === p.tracks.length - 1} title="下へ" onClick={() => moveTrack(p, j, j + 1)}>↓</button>
                  <button className="ghost icon-btn" disabled={busy} title="プレイリストから外す（曲は残ります）"
                    onClick={() => ops.setTracks(p.index, p.tracks.filter(x => x !== id))}>×</button>
                </div>
              )
            })}
          </div>
        )
      })}
      {pls.length > 1 && <div className="hint muted">プレイリストをドラッグすると並べ替えられます。名前はダブルクリックでも変えられます。</div>}
      {confirmDel && (
        <div className="modal-bg" onClick={() => setConfirmDel(null)}>
          <div className="modal" onClick={e => e.stopPropagation()}>
            <h3>プレイリスト「{confirmDel.name}」を削除しますか？</h3>
            <p className="muted">曲は Walkman に残ります。削除の前に自動でバックアップを取ります。</p>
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
