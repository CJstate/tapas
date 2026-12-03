interface AvatarProps {
  name: string
}

/** The first letter of the name on the accent color, as the Intelligence Hub sidebar draws a person. Decorative: the control around it carries the name. */
export function Avatar({ name }: AvatarProps) {
  const initial = Array.from(name.trim())[0]?.toLocaleUpperCase() ?? ''
  return (
    <span className="avatar" aria-hidden="true">
      {initial}
    </span>
  )
}
