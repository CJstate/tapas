// Home: the person's daily brief. The date and the mark, the painting of the
// day with a greeting, their most recently used apps, and starter ideas that
// open the chat with a prompt to build one. A person who may chat but has no
// chat app yet is offered to create it. "Your day" (meetings and runs) and
// the weather come later.
import { Link } from 'react-router'
import type { Workspace } from '../../api'
import { BrandLogo } from '../../components/BrandLogo'
import { KindLogo } from '../../components/KindLogo'
import { useMe, useWorkspaces } from '../../lib/queries'
import { usePicture } from '../apps/CardThumb'
import { useChatStatus, useStartChatInBackground } from '../chat/queries'
import { ChatSetup } from './ChatSetup'
import { chatWithPrompt, greeting } from '../chat/shell'
import { metPage, paintingOf } from './paintings'
import { recentApps, usedLabel } from './recent'
import { STARTERS, type Starter } from './starters'

/** The app's picture when it has one that loads, else its kind's logo on a quiet ground. */
function AppPicture({ app }: { app: Workspace }) {
  const [url, fail] = usePicture(app.thumbnail)
  return (
    <div className="home-tile-pic" aria-hidden="true">
      {url ? <img src={url} alt="" loading="lazy" decoding="async" onError={fail} /> : <KindLogo kind={app.kind} big />}
    </div>
  )
}

function RecentApp({ app }: { app: Workspace }) {
  return (
    <Link className="home-tile" to={`/apps/${encodeURIComponent(app.name)}`}>
      <AppPicture app={app} />
      <span className="home-tile-body">
        <span className="home-tile-name">{app.displayName || app.name}</span>
        <span className="home-tile-meta">{usedLabel(app.lastActiveAt)}</span>
      </span>
    </Link>
  )
}

/** A starter's drawing: three board columns, or five bars of a chart. */
function StarterPicture({ starter }: { starter: Starter }) {
  return (
    <div className={`home-tile-pic home-starter-pic ${starter.preview}`} aria-hidden="true">
      <span className="home-starter-tag">{starter.tag}</span>
      {starter.preview === 'board' ? (
        <span className="home-board">
          {[1, 2, 1].map((cards, i) => (
            <span key={i} className="home-board-col">
              {Array.from({ length: cards }, (_, j) => (
                <span key={j} className="home-board-card" />
              ))}
            </span>
          ))}
        </span>
      ) : (
        <span className="home-bars">
          {[31, 45, 25, 54, 39].map((h, i) => (
            <span key={i} className={i === 3 ? 'on' : undefined} style={{ height: h }} />
          ))}
        </span>
      )}
    </div>
  )
}

function StarterTile({ starter }: { starter: Starter }) {
  return (
    <Link className="home-tile" to={chatWithPrompt(starter.prompt)}>
      <StarterPicture starter={starter} />
      <span className="home-tile-body">
        <span className="home-tile-name">{starter.title}</span>
        <span className="home-tile-meta">Suggestion</span>
      </span>
    </Link>
  )
}

function RecentApps() {
  const apps = useWorkspaces().data
  if (!apps) return <div className="home-recent-grid" aria-busy="true" />
  const recent = recentApps(apps)
  if (recent.length === 0) {
    return (
      <p className="home-empty">
        No apps yet. <Link to="/apps/new">Make your first app</Link>.
      </p>
    )
  }
  return (
    <ul className="home-recent-grid">
      {recent.map((app) => (
        <li key={app.name}>
          <RecentApp app={app} />
        </li>
      ))}
    </ul>
  )
}

export function Home() {
  const me = useMe().data
  // Starters open the chat: shown only to whoever has it.
  const chat = useChatStatus().data?.enabled === true
  // A stopped chat app starts now, so pi is ready and the conversations list.
  useStartChatInBackground(true)
  const now = new Date()
  const painting = paintingOf(now)
  const first = me?.displayName?.split(' ')[0]
  const weekday = now.toLocaleDateString(undefined, { weekday: 'long' })
  const date = now.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric', year: 'numeric' })
  return (
    <div className="home">
      <header className="home-head">
        <span />
        <span className="home-mark" aria-hidden="true">
          <BrandLogo />
        </span>
        <time className="home-date" dateTime={now.toISOString().slice(0, 10)}>
          {date}
        </time>
      </header>
      <figure className="home-hero">
        <div className="home-hero-art">
          <img src={painting.src} alt="" decoding="async" />
          <h1 className="home-hero-title">
            <span className="home-weekday">{weekday}</span>{' '}
            <span className="home-greet">{first ? `${greeting(now)}, ${first}` : greeting(now)}</span>
          </h1>
        </div>
        <figcaption className="home-credit">
          Today's picture: <a href={metPage(painting)} target="_blank" rel="noopener noreferrer">{painting.title}</a>
          <br />
          {painting.artist}, {painting.date}
          <br />
          The Met, Open Access
        </figcaption>
      </figure>
      <ChatSetup />
      <section className="home-apps" aria-labelledby="home-apps-h">
        <h2 id="home-apps-h" className="display home-sec-h">
          Apps
        </h2>
        <div className={chat ? 'home-apps-cols' : 'home-apps-cols solo'}>
          <section aria-labelledby="home-recent-h">
            <div className="home-col-head">
              <h3 id="home-recent-h">Your recent apps</h3>
              <Link className="home-all" to="/apps">
                View all
              </Link>
            </div>
            <RecentApps />
          </section>
          {chat && (
            <section aria-labelledby="home-build-h">
              <div className="home-col-head">
                <h3 id="home-build-h">Build a new app</h3>
              </div>
              <ul className="home-build-list">
                {STARTERS.map((s) => (
                  <li key={s.title}>
                    <StarterTile starter={s} />
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      </section>
    </div>
  )
}

export default Home
