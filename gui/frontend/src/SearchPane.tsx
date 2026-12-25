import { useEffect, useState } from 'react'
import { CancelDownloads, Download, Library, MyLists, Search, SetLogin, YtDlpStatus } from '../wailsjs/go/main/App'
import { main, source } from '../wailsjs/go/models'
import { EventsOn } from '../wailsjs/runtime/runtime'
import { VIDEO_MIME, fmtMs } from './util'

type DLState = { status: 'waiting' | 'downloading' | 'done' | 'error' | 'cancelled'; fraction: number; message: string }

type DownloadEvent = {
  key: string; status: DLState['status']; fraction: number; message: string; items?: main.QueueItem[]
}

type Site = 'youtube' | 'niconico' | 'x'
const SITES: { id: Site; label: string; hint: string }[] = [
  { id: 'youtube', label: 'YouTube', hint: '曲を探す' },
  { id: 'niconico', label: 'ニコニコ', hint: '曲を探す' },
  { id: 'x', label: 'X', hint: 'ポストの URL' },
]

/**
 * A list being shown: "mine:<site>" (all of the user's lists), or one list (source.Library), and
 * the list it was opened from.
 */
type Listing = { list: string; title: string; page: number; more: boolean; parent?: Listing; parentItems?: source.Item[] }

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

/**
 * Search YouTube / niconico (or open a URL) with yt-dlp and download into the transfer queue.
 * "ログインする" uses Firefox's login (the only browser whose cookies yt-dlp can read on Windows) to
 * show the user's own lists: liked videos, watch later, playlists / mylists.
 */
export default function SearchPane({ hidden, onDownloaded, onError }: Props) {
  const [status, setStatus] = useState<main.YtDlpStatus | null>(null)
  const [query, setQuery] = useState('')
  const [searching, setSearching] = useState(false)
  const [results, setResults] = useState<source.Item[] | null>(null)
  const [album, setAlbum] = useState('')
  const [dl, setDl] = useState<Record<string, DLState>>({})
  const [site, setSite] = useState<Site>(() => load('wmu.site', 'youtube') as Site)
  const [loggedIn, setLoggedIn] = useState(() => load('wmu.login', '') === '1')
  const [split, setSplit] = useState(() => load('wmu.split', '1') === '1')
  const [listing, setListing] = useState<Listing | null>(null)
  useEffect(() => save('wmu.split', split ? '1' : '0'), [split])
  useEffect(() => save('wmu.site', site), [site])
  useEffect(() => {
    save('wmu.login', loggedIn ? '1' : '')
    SetLogin(loggedIn)
  }, [loggedIn])

  useEffect(() => { YtDlpStatus().then(setStatus) }, [])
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

  // runs a read of results, one at a time
  const reading = async (f: () => Promise<void>) => {
    if (searching) return
    setSearching(true)
    try {
      await f()
    } catch (e) {
      onError(String(e))
    } finally {
      setSearching(false)
    }
  }

  const doSearch = () => {
    if (!query.trim()) return
    reading(async () => {
      setResults(await Search(site, query.trim(), 20))
      setListing(null)
    })
  }

  // all of the user's lists on the current site
  const showMine = () => reading(async () => {
    const items = await MyLists(site)
    setResults(items)
    setListing({ list: `mine:${site}`, title: '自分のリスト', page: 1, more: false })
  })
  const login = () => reading(async () => {
    await SetLogin(true)
    if (site === 'x') { setLoggedIn(true); return } // X has no lists: the login is used for posts that need it
    try {
      const items = await MyLists(site)
      setLoggedIn(true)
      setResults(items)
      setListing({ list: `mine:${site}`, title: '自分のリスト', page: 1, more: false })
    } catch (e) {
      await SetLogin(false)
      throw e
    }
  })
  const logout = () => {
    setLoggedIn(false)
    if (listing) {
      setListing(null)
      setResults(null)
    }
  }

  // opens a list in the current one (page 1)
  const openItem = (it: source.Item) => {
    const list = it.id.includes(':') ? it.id : it.site === 'niconico' ? `niconico:mylist:${it.id}` : `youtube:playlist:${it.id}`
    reading(async () => {
      const p = await Library(list, 1)
      setListing({ list, title: it.title, page: 1, more: p.more, parent: listing ?? undefined, parentItems: listing ? results ?? [] : undefined })
      setResults(p.items)
    })
  }
  const moreList = () => {
    if (!listing) return
    reading(async () => {
      const p = await Library(listing.list, listing.page + 1)
      const seen = new Set((results ?? []).map(it => it.id))
      setResults(r => [...(r ?? []), ...p.items.filter(it => !seen.has(it.id))])
      setListing({ ...listing, page: listing.page + 1, more: p.more })
    })
  }
  const back = () => {
    if (!listing?.parent) return
    setResults(listing.parentItems ?? [])
    setListing(listing.parent)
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
  const downloadable = (results ?? []).filter(it => !it.live && it.kind !== 'list' && dl[it.id]?.status !== 'done' && !active(it.id))
  const hasLists = site === 'youtube' || site === 'niconico'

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
          {searching ? '…' : isURL ? '開く' : '検索'}
        </button>
      </div>
      {status?.installed && (
        <div className="my-lists">
          {!loggedIn ? (
            <button className="chip" disabled={searching} onClick={login}>ログインする</button>
          ) : (
            <>
              {hasLists && (
                <button className={`chip ${listing?.list === `mine:${site}` ? 'on' : ''}`} disabled={searching} onClick={showMine}>自分のリスト</button>
              )}
              <span className="muted small">Firefox でログイン中</span>
              <button className="link" onClick={logout}>ログアウト</button>
            </>
          )}
        </div>
      )}
      <div className="search-opts">
        <input value={album} placeholder="プレイリスト名（任意）" onChange={e => setAlbum(e.target.value)} />
        <label className="check">
          <input type="checkbox" checked={split} onChange={e => setSplit(e.target.checked)} />
          チャプターで分割
        </label>
        {results && downloadable.length > 1 && (
          <button className="small-btn" onClick={() => download(downloadable)}>すべて取得（{downloadable.length}）</button>
        )}
        {running && <button className="small-btn danger" onClick={() => CancelDownloads()}>取り消し</button>}
      </div>

      {listing && results && (
        <div className="list-head">
          {listing.parent && <button className="link" onClick={back}>← {listing.parent.title}</button>}
          <b>{listing.title}</b>
          {!listing.list.startsWith('mine:') && <span className="muted small">{results.length}{listing.more ? '+' : ''} 件</span>}
        </div>
      )}
      <div className="scroll">
        {!status ? null : !status.installed ? (
          <div className="empty">
            <div>yt-dlp がありません</div>
            <div className="small"><code>winget install yt-dlp.yt-dlp</code></div>
          </div>
        ) : results === null ? (
          <div className="dropzone">
            <div className="big">曲を探す</div>
          </div>
        ) : results.length === 0 ? (
          <div className="empty">{listing ? '空です' : '見つかりませんでした'}</div>
        ) : (
          results.map(it => {
            const s = dl[it.id]
            if (it.kind === 'list') {
              return (
                <div className="result list-item" key={`list:${it.id}`} onDoubleClick={() => openItem(it)}>
                  <div className="thumb">
                    {it.thumbnail ? <img src={it.thumbnail} alt="" loading="lazy" referrerPolicy="no-referrer" /> : <span className="list-icon">≡</span>}
                  </div>
                  <div className="result-meta">
                    <div className="result-title" title={it.title}>{it.title || '(無題)'}</div>
                    {it.count > 0 && <div className="muted small">{it.count} 本</div>}
                  </div>
                  <div className="result-action">
                    <button className="small-btn" disabled={searching} onClick={() => openItem(it)}>開く</button>
                  </div>
                </div>
              )
            }
            return (
              <div className={`result ${s?.status === 'done' ? 'done' : ''}`} key={it.id || it.url}
                draggable={!it.live && !active(it.id) && s?.status !== 'done'}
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
                    {it.channel}{it.count > 1 ? `${it.channel ? '・' : ''}動画 ${it.count} 本` : ''}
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
        {listing?.more && results && results.length > 0 && (
          <div className="more-row">
            <button className="small-btn" disabled={searching} onClick={moreList}>{searching ? '…' : 'さらに読み込む'}</button>
          </div>
        )}
      </div>
      {status?.installed && (
        <div className="search-foot muted small">
          <span>yt-dlp {status.version}</span>
          <div className="spacer" />
        </div>
      )}
    </div>
  )
}
