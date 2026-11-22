import { useEffect, useState } from 'react'
import { ArtistWidth, MatchRelease, SearchReleases, SetCoverFromRelease } from '../wailsjs/go/main/App'
import { main } from '../wailsjs/go/models'
import { QGroup, QTrack, fmtMs, limits } from './util'

type Props = {
  group: QGroup
  onApply: (patch: Partial<QGroup>) => void
  onClose: () => void
  onError: (msg: string) => void
}

/**
 * Looks a group of queued songs up on MusicBrainz (as an album) and fills in the playlist name, song
 * titles and order, artist, genre and cover (the album cover for every song).
 */
export default function MetaSearch({ group, onApply, onClose, onError }: Props) {
  const album = group
  const [qAlbum, setQAlbum] = useState(group.dest === 'none' ? '' : group.name)
  const [qArtist, setQArtist] = useState(group.tracks.find(t => t.artist)?.artist ?? '')
  const [results, setResults] = useState<main.ReleaseResult[] | null>(null)
  const [searching, setSearching] = useState(false)
  const [picked, setPicked] = useState<main.ReleaseMatch | null>(null)
  const [loading, setLoading] = useState('')
  const [opt, setOpt] = useState({ titles: true, order: true, album: true, artist: true, genre: true, cover: true })

  const search = async () => {
    setSearching(true)
    setPicked(null)
    try {
      setResults(await SearchReleases(qAlbum, qArtist, album.tracks.length))
    } catch (e) {
      onError(String(e))
    } finally {
      setSearching(false)
    }
  }
  useEffect(() => { if (qAlbum.trim() || qArtist.trim()) search() }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const pick = async (r: main.ReleaseResult) => {
    setLoading(r.id)
    try {
      const local = album.tracks.map(t => main.LocalTrack.createFrom({ title: t.title, durationMs: t.durationMs, trackNo: t.trackNo }))
      const m = await MatchRelease(r.id, local)
      setPicked(m)
      setOpt(o => ({ ...o, artist: !!m.artist, cover: true }))
    } catch (e) {
      onError(String(e))
    } finally {
      setLoading('')
    }
  }

  const apply = async () => {
    if (!picked) return
    const rel = picked.release
    const patch: Partial<QGroup> = {}
    let tracks: QTrack[] = album.tracks.map((t, i) => {
      const j = picked.match[i]
      if (j < 0) return t
      const rt = rel.tracks[j]
      return { ...t, title: opt.titles ? rt.title : t.title, genre: opt.genre && rel.genre ? rel.genre : t.genre } as QTrack
    })
    if (opt.order) {
      // matched tracks in release order, unmatched ones after them in their current order
      const pos = (i: number) => (picked.match[i] >= 0 ? picked.match[i] : 1e6 + i)
      tracks = tracks.map((t, i) => ({ t, p: pos(i) })).sort((a, b) => a.p - b.p).map(x => x.t)
    }
    if (opt.artist && picked.artist) {
      const w = await ArtistWidth(picked.artist)
      tracks = tracks.map(t => ({ ...t, artist: picked.artist, artistWidth: w } as QTrack))
    }
    if (opt.album && group.dest === 'new') patch.name = rel.title
    if (opt.cover && limits.covers) {
      setLoading('cover')
      try {
        const key = `grp:${group.gid}`
        const url = await SetCoverFromRelease(key, rel.id, rel.releaseGroupId)
        tracks = tracks.map(t => ({ ...t, coverKey: key, coverUrl: url, crop: undefined } as QTrack))
      } catch (e) {
        onError(String(e))
      } finally {
        setLoading('')
      }
    }
    patch.tracks = tracks
    onApply(patch)
    onClose()
  }

  const matched = picked ? picked.match.filter(j => j >= 0).length : 0
  const check = (k: keyof typeof opt, label: string, disabled = false) => (
    <label className="check"><input type="checkbox" checked={opt[k] && !disabled} disabled={disabled}
      onChange={e => setOpt(o => ({ ...o, [k]: e.target.checked }))} />{label}</label>
  )
  return (
    <div className="modal-bg" onClick={onClose}>
      <div className="modal editor meta" onClick={e => e.stopPropagation()}>
        <h3>曲情報を検索（MusicBrainz）</h3>
        <div className="search-bar flush">
          <input value={qAlbum} placeholder="アルバム名" onChange={e => setQAlbum(e.target.value)}
            onKeyDown={e => { if (e.key === 'Enter') search() }} />
          <input value={qArtist} placeholder="アーティスト（省略可）" onChange={e => setQArtist(e.target.value)}
            onKeyDown={e => { if (e.key === 'Enter') search() }} />
          <button className="primary" disabled={searching} onClick={search}>{searching ? '検索中…' : '検索'}</button>
        </div>

        {!picked && (
          <div className="editor-tracks meta-results">
            {results === null && !searching && <div className="empty">アルバム名を入れて検索してください</div>}
            {results?.length === 0 && <div className="empty">見つかりませんでした。表記を変えて試してください</div>}
            {results?.map(r => (
              <button key={r.id} className="meta-row" disabled={!!loading} onClick={() => pick(r)}>
                <img src={r.thumb} alt="" loading="lazy" onError={e => { (e.target as HTMLImageElement).style.visibility = 'hidden' }} />
                <div className="meta-text">
                  <div className="album-title">{r.title}</div>
                  <div className="muted">{r.artist}</div>
                  <div className="muted small">
                    {[r.date, r.country, r.format, r.type, `${r.trackCount} 曲`].filter(Boolean).join(' ・ ')}
                    {r.trackCount === album.tracks.length && <span className="badge pass">曲数が一致</span>}
                  </div>
                </div>
                <span className="muted">{loading === r.id ? '読み込み中…' : '選ぶ ›'}</span>
              </button>
            ))}
          </div>
        )}

        {picked && (
          <>
            <div className="row">
              <button className="link" onClick={() => setPicked(null)}>‹ 検索結果に戻る</button>
              <div className="spacer" />
              <span className="muted">{matched}/{album.tracks.length} 曲を対応づけました</span>
            </div>
            <div className="muted">
              <b>{picked.release.title}</b> ・ {picked.release.artist}
              {picked.release.genre && <> ・ {picked.release.genre}</>}
            </div>
            <div className="editor-tracks">
              <table className="meta-map">
                <thead><tr><th>キューの曲</th><th>→</th><th>MusicBrainz</th></tr></thead>
                <tbody>
                  {album.tracks.map((t, i) => {
                    const j = picked.match[i]
                    const rt = j >= 0 ? picked.release.tracks[j] : null
                    return (
                      <tr key={t.id} className={rt ? '' : 'unmatched'}>
                        <td>{t.title}<span className="muted"> {fmtMs(t.durationMs)}</span></td>
                        <td className="muted">→</td>
                        <td>{rt ? <>{rt.disc > 1 ? `${rt.disc}-` : ''}{rt.number}. {rt.title}<span className="muted"> {rt.lengthMs ? fmtMs(rt.lengthMs) : ''}</span></> : <span className="muted">対応なし（そのまま）</span>}</td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
            <div className="meta-opts">
              {check('album', 'プレイリスト名（アルバム名）', group.dest !== 'new')}
              {check('titles', '曲名')}
              {check('order', '曲順（曲番号）')}
              {check('genre', 'ジャンル', !picked.release.genre)}
              {check('artist', picked.artist ? `アーティスト「${picked.artist}」` : `アーティスト（${limits.artistMax > 0 ? `幅 ${limits.artistMax} を超える` : '長すぎる'}ので使えません）`, !picked.artist)}
              {check('cover', limits.covers ? 'ジャケット（全曲）' : 'ジャケット（この機種は非対応）', !limits.covers)}
            </div>
          </>
        )}
        <div className="modal-actions">
          <span className="muted small">データ: MusicBrainz / Cover Art Archive</span>
          <div className="spacer" />
          <button className="ghost" onClick={onClose}>閉じる</button>
          {picked && <button className="primary" disabled={!!loading} onClick={apply}>{loading === 'cover' ? 'ジャケットを取得中…' : '反映する'}</button>}
        </div>
      </div>
    </div>
  )
}
