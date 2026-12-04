import { ExternalLink } from 'lucide-react'
import { Card } from '../../components/Card'
import { buildLink } from '../../lib/github'
import { useServerInfo } from '../../lib/queries'

const REPO = 'https://github.com/nebari-dev/tapas'

/** Settings, About: the build of Tapas that runs, and where to read more. */
export function About() {
  const info = useServerInfo().data
  if (!info) return null
  const build = buildLink(info)
  return (
    <section className="section" aria-label="About">
      <Card className="pad">
        <dl className="kv">
          <dt>Version</dt>
          <dd>
            <a className="mono" href={build.href} target="_blank" rel="noopener noreferrer">
              {build.label}
            </a>
          </dd>
          {info.commit && (
            <>
              <dt>Commit</dt>
              <dd className="mono">{info.commit}</dd>
            </>
          )}
          <dt>Source</dt>
          <dd>
            <a href={REPO} target="_blank" rel="noopener noreferrer">
              nebari-dev/tapas
            </a>
          </dd>
          {info.apiDocs && (
            <>
              <dt>API</dt>
              <dd>
                <a href="/api/docs/" target="_blank" rel="noopener">
                  API docs <ExternalLink size={12} aria-hidden="true" />
                </a>
              </dd>
            </>
          )}
        </dl>
      </Card>
    </section>
  )
}
