import { useEffect, useState } from 'react'
import { CancelDownloads, Download, Search, SetCookiesBrowser, YtDlpStatus } from '../wailsjs/go/main/App'
import { main, source } from '../wailsjs/go/models'
import { EventsOn } from '../wailsjs/runtime/runtime'
import { VIDEO_MIME, fmtMs } from './util'

type DLState = { status: 'waiting' | 'downloading' | 'done' | 'error' | 'cancelled'; fraction: number; message: string }

type DownloadEvent = {
  key: string; status: DLState['status']; fraction: number; message: string; items?: main.QueueItem[]
}

type Site = 'youtube' | 'niconico' | 'x'
const SITES: { id: Site; label: string; hint: string }[] = [
  { id: 'youtube', label: 'YouTube', hint: '曲名・アーティスト名、または URL（動画・プレイリスト）' },
  { id: 'niconico', label: 'ニコニコ', hint: '曲名・タグ、または URL（動画・マイリスト・シリーズ）' },
  { id: 'x', label: 'X', hint: 'ポストの URL（X は検索できません）' },
]

/** Reads a per-viewer setting; storage can be unavailable. */
function load(key: string, def: string) {
  try { return localStorage.getItem(key) ?? def } catch { return def }
}
function save(key: string, v: string) {
  try { localStorage.setItem(key, v) } catch { /* ignore */ }
}

type Props = {
  hidden: boolean
  /** key is the result's ID (see Download) */
  onDownloaded: (items: main.QueueItem[], key: string) => void
  onError: (msg: string) => void
}

/** Search YouTube (or open a video / playlist URL) with yt-dlp and download into the transfer queue. */
export default function SearchPane({ hidden, onDownloaded, onError }: Props) {
  const [status, setStatus] = useState<main.YtDlpStatus | null>(null)
  const [query, setQuery] = useState('')
  const [searching, setSearching] = useState(false)
  const [results, setResults] = useState<source.Item[] | null>(null)
  const [album, setAlbum] = useState('')
  const [dl, setDl] = useState<Record<string, DLState>>({})
  const [site, setSite] = useState<Site>(() => load('wmu.site', 'youtube') as Site)
  const [cookies, setCookies] = useState(() => load('wmu.cookies', ''))
  const [split, setSplit] = useState(() => load('wmu.split', '1') === '1')
  useEffect(() => save('wmu.split', split ? '1' : '0'), [split])

  useEffect(() => { YtDlpStatus().then(setStatus) }, [])
  useEffect(() => {
    save('wmu.cookies', cookies)
    SetCookiesBrowser(cookies).catch(e => onError(String(e)))
  }, [cookies, onError])
  useEffect(() => save('wmu.site', site), [site])

  useEffect(() => EventsOn('download:progress', (e: DownloadEvent) => {
    setDl(d => ({ ...d, [e.key]: { status: e.status, fraction: e.fraction, message: e.message } }))
    if (e.status === 'done' && e.items?.length) onDownloaded(e.items, e.key)
    if (e.status === 'error') onError(`ダウンロードに失敗しました: ${e.message}`)
  }), [onDownloaded, onError])
  // the songs of a download were transferred or removed from the queue (their files are deleted):
  // the result can be downloaded again
  useEffect(() => EventsOn('download:released', (key: string) => {
    setDl(d => {
      const { [key]: _, ...rest } = d
      return rest
    })
  }), [])

  const doSearch = async () => {
    if (!query.trim() || searching) return
    setSearching(true)
    try {
      setResults(await Search(site, query.trim(), 20))
    } catch (e) {
      onError(String(e))
    } finally {
      setSearching(false)
    }
  }

  const active = (id: string) => ['waiting', 'downloading'].includes(dl[id]?.status ?? '')
  const siteInfo = SITES.find(s => s.id === site) ?? SITES[0]
  const isURL = /^https?:\/\//i.test(query.trim())
  const download = async (items: source.Item[]) => {
    const todo = items.filter(it => !it.live && !active(it.id) && dl[it.id]?.status !== 'done')
    if (!todo.length) return
    try {
      await Download(todo.map(it => main.DownloadRequest.createFrom({ key: it.id, url: it.url, album: album.trim(), split })))
    } catch (e) {
      onError(String(e))
    }
  }

  const running = Object.values(dl).some(s => s.status === 'waiting' || s.status === 'downloading')
  const downloadable = (results ?? []).filter(it => !it.live && dl[it.id]?.status !== 'done' && !active(it.id))

  return (
    <div className="search-pane" style={hidden ? { display: 'none' } : undefined}>
      <div className="search-bar">
        <div className="tabs sites">
          {SITES.map(s => (
            <button key={s.id} className={site === s.id ? 'on' : ''} onClick={() => setSite(s.id)}>{s.label}</button>
          ))}
        </div>
        <input value={query} placeholder={siteInfo.hint}
          onChange={e => setQuery(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter') doSearch() }}
          disabled={!status?.installed} />
        <button className="primary" onClick={doSearch}
          disabled={!status?.installed || searching || !query.trim() || (site === 'x' && !isURL)}>
          {searching ? '検索中…' : isURL ? '開く' : '検索'}
        </button>
      </div>
      <div className="search-opts">
        <input value={album} placeholder="まとめるプレイリスト名（空欄ならプレイリストに入れない）" onChange={e => setAlbum(e.target.value)} />
        <label className="check" title="メドレーや全曲動画など、チャプターが曲ごとに分かれている動画を、チャプターごとの曲に分けて 1 つのプレイリストにします（再エンコードなし）。歌詞の行ごとや曲の部分ごとのチャプターは分けません">
          <input type="checkbox" checked={split} onChange={e => setSplit(e.target.checked)} />
          チャプターで分割
        </label>
        {results && downloadable.length > 1 && (
          <button className="small-btn" onClick={() => download(downloadable)}>表示中をすべて取得（{downloadable.length}）</button>
        )}
        {running && <button className="small-btn danger" onClick={() => CancelDownloads()}>取り消し</button>}
      </div>

      <div className="scroll">
        {!status ? null : !status.installed ? (
          <div className="empty">
            <div>yt-dlp が見つかりません。</div>
            <div className="small">PowerShell で <code>winget install yt-dlp.yt-dlp</code> を実行してから、アプリを起動し直してください。</div>
          </div>
        ) : results === null ? (
          <div className="dropzone">
            <div className="big">yt-dlp で曲を探してダウンロード</div>
            <div className="muted">YouTube・ニコニコ動画は曲名で検索できます。X はポストの URL を入れてください（動画の音声だけを取り出します）。</div>
            <div className="muted">検索結果を左の Walkman のプレイリストへドラッグすると、そのプレイリストに追加する曲としてダウンロードします。</div>
            <div className="muted">取得した曲は転送キューに入ります。ダウンロードしたファイルは一時ファイルで、転送したとき・キューから外したとき・アプリを閉じたときに削除します。AAC 44.1kHz はそのまま、それ以外は AAC 320kbps に変換して転送します。サムネイルがジャケットになります。</div>
            <div className="muted small">X で「ログインが必要」と出るときは、下の「ログイン情報」でログイン済みのブラウザを選んでください（Chrome は起動中だと読めないことがあります。Firefox が確実です）。</div>
            <div className="muted">タイトルは動画の情報から決めます。キューで直してから転送してください。</div>
            <div className="muted small">ダウンロードしたものの扱いは、各サービスの利用規約と著作権の範囲で利用してください。</div>
          </div>
        ) : results.length === 0 ? (
          <div className="empty">見つかりませんでした</div>
        ) : (
          results.map(it => {
            const s = dl[it.id]
            return (
              <div className={`result ${s?.status === 'done' ? 'done' : ''}`} key={it.id || it.url}
                draggable={!it.live && !active(it.id) && s?.status !== 'done'}
                title={!it.live ? '左の Walkman のプレイリストへドラッグすると、そのプレイリストに追加する曲としてダウンロードします' : undefined}
                onDragStart={e => {
                  e.dataTransfer.setData(VIDEO_MIME, JSON.stringify({ id: it.id, url: it.url, title: it.title }))
                  e.dataTransfer.effectAllowed = 'copy'
                }}>
                <div className="thumb">
                  {it.thumbnail ? <img src={it.thumbnail} alt="" loading="lazy" referrerPolicy="no-referrer" /> : null}
                  {it.duration > 0 && <span className="dur">{fmtMs(it.duration * 1000)}</span>}
                </div>
                <div className="result-meta">
                  <div className="result-title" title={it.title}>{it.title}</div>
                  <div className="muted small">
                    {it.channel}{it.count > 1 ? `${it.channel ? '・' : ''}動画 ${it.count} 本（まとめて取得）` : ''}
                  </div>
                  {s?.status === 'downloading' && (
                    <div className="dlbar"><div style={{ width: s.fraction >= 0 ? `${s.fraction * 100}%` : '15%' }} className={s.fraction < 0 ? 'indet' : ''} /></div>
                  )}
                  {s?.status === 'error' && <div className="err small" title={s.message}>{s.message}</div>}
                </div>
                <div className="result-action">
                  {it.live ? <span className="muted small">ライブ配信</span>
                    : s?.status === 'done' ? <span className="ok small">✓ キューに追加</span>
                      : s?.status === 'waiting' ? <span className="muted small">待機中</span>
                        : s?.status === 'downloading' ? <span className="muted small">{s.fraction >= 0 ? `${Math.round(s.fraction * 100)}%` : '準備中'}</span>
                          : <button className="small-btn" onClick={() => download([it])}>{s ? '再取得' : '取得'}</button>}
                </div>
              </div>
            )
          })
        )}
      </div>
      {status?.installed && (
        <div className="search-foot muted small">
          <span>yt-dlp {status.version}</span>
          <label className="cookie-opt" title="yt-dlp にブラウザのログイン情報（Cookie）を使わせます。X の一部のポストで必要です">
            ログイン情報:
            <select value={cookies} onChange={e => setCookies(e.target.value)}>
              <option value="">使わない</option>
              <option value="firefox">Firefox</option>
              <option value="edge">Edge</option>
              <option value="chrome">Chrome</option>
              <option value="brave">Brave</option>
            </select>
          </label>
          <div className="spacer" />
        </div>
      )}
    </div>
  )
}
