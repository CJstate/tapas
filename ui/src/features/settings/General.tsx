import { Monitor, Moon, Sun } from 'lucide-react'
import { Card } from '../../components/Card'
import { Segmented } from '../../components/Segmented'
import { buildLink } from '../../lib/github'
import { useServerInfo } from '../../lib/queries'
import { setTheme, useTheme, type Theme } from '../../lib/theme'

const THEMES: { value: Theme; label: string; icon: typeof Sun }[] = [
  { value: 'system', label: 'System', icon: Monitor },
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
]

/** Settings, General: the appearance, and the build of Tapas that runs. */
export function General() {
  const theme = useTheme()
  const info = useServerInfo().data
  const build = info?.version ? buildLink(info) : null
  return (
    <section className="section settings-general" aria-label="General">
      <Card className="pad">
        <h2 className="card-h">Appearance</h2>
        <p className="sub">System follows your computer's light or dark setting.</p>
        <Segmented label="Appearance" value={theme} options={THEMES} onChange={setTheme} />
      </Card>
      {build && (
        <Card className="pad">
          <h2 className="card-h">About</h2>
          <p className="sub">
            This is Tapas{' '}
            <a className="mono" href={build.href} target="_blank" rel="noopener noreferrer">
              {build.label}
            </a>
            .
          </p>
        </Card>
      )}
    </section>
  )
}
