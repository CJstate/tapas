import { brand, shortName } from '../lib/brand'
import { RingMark } from './RingMark'

/** The install's logo, with the dark theme's own when it has one; the ring mark without branding. */
export function BrandLogo() {
  const { logoLight, logoDark } = brand()
  if (!logoLight) return <RingMark />
  if (!logoDark) return <img className="brand-logo" src={logoLight} alt="" />
  return (
    <>
      <img className="brand-logo brand-logo-light" src={logoLight} alt="" />
      <img className="brand-logo brand-logo-dark" src={logoDark} alt="" />
    </>
  )
}

/**
 * The sidebar's header: the ring and the short name ("Powershift"), or the
 * install's own logo, which carries its name, with the name for screen readers.
 */
export function SideBrand() {
  const { name, logoLight, logoDark } = brand()
  return (
    <div className="side-brand" title={name}>
      {logoLight ? (
        <>
          <img className={`side-brand-logo${logoDark ? ' brand-logo-light' : ''}`} src={logoLight} alt="" />
          {logoDark && <img className="side-brand-logo brand-logo-dark" src={logoDark} alt="" />}
          <span className="sr-only">{name}</span>
        </>
      ) : (
        <>
          <RingMark className="side-brand-mark" />
          <span className="side-brand-name">{shortName(name)}</span>
        </>
      )}
    </div>
  )
}

/**
 * The install's name beside its logo. A custom logo carries the name itself,
 * so then the name is kept for screen readers only and not shown twice.
 */
export function BrandName() {
  const { name, logoLight } = brand()
  return <div className={logoLight ? 'brand-name sr-only' : 'brand-name'}>{name}</div>
}
