// Home: the person's daily brief. The animated mark and a greeting by first
// name, "Today" with its date and the day's workflow runs, new updates (what
// waits on the person) and their most recently used apps. A person who may
// chat but has no chat app yet is offered to create it. Meetings, the day's
// summary and the weather come later: they need data the gateway does not
// serve yet.
import { Link } from 'react-router'
import type { Workspace } from '../../api'
import { BrandLogo } from '../../components/BrandLogo'
import { KindLogo } from '../../components/KindLogo'
import { useMe, useWorkspaces } from '../../lib/queries'
import { usePicture } from '../apps/CardThumb'
import { useStartChatInBackground } from '../chat/queries'
import { greeting } from '../chat/shell'
import { ChatSetup } from './ChatSetup'
import { recentApps, usedLabel } from './recent'
import { Today } from './Today'
import { Updates } from './Updates'

/** The app's picture when it has one that loads, framed like a screen; else its kind's logo. */
function AppPicture({ app }: { app: Workspace }) {
  const [url, fail] = usePicture(app.thumbnail)
  return (
    <div className="home-tile-pic" aria-hidden="true">
      {url ? (
        <img className="home-tile-shot" src={url} alt="" loading="lazy" decoding="async" onError={fail} />
      ) : (
        <KindLogo kind={app.kind} big />
      )}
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
  // A stopped chat app starts now, so pi is ready and the conversations list.
  useStartChatInBackground(true)
  const now = new Date()
  const first = me?.displayName?.split(' ')[0]
  return (
    <div className="home">
      <header className="home-head">
        <div className="home-hello">
          <span className="home-mark">
            <BrandLogo mark="done" />
          </span>
          <h1 className="home-title">
            <span className="home-greet">{greeting(now)}</span>
            {first && (
              <>
                {' '}
                <span className="home-name">{first}</span>
              </>
            )}
          </h1>
        </div>
      </header>
      <ChatSetup />
      <Today now={now} />
      <Updates />
      <section className="home-apps" aria-labelledby="home-recent-h">
        <div className="home-sec-head">
          <h2 id="home-recent-h" className="home-sec-h">
            Recent apps
          </h2>
          <Link className="home-all" to="/apps">
            View all
          </Link>
        </div>
        <RecentApps />
      </section>
    </div>
  )
}

export default Home
