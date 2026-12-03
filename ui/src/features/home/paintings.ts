// Home's picture of the day: public-domain paintings from The Metropolitan
// Museum of Art's Open Access collection (CC0), bundled so Home asks no other
// site for anything. Each was cropped to a wide band (2.2:1, a 3% inset to
// drop the frame's edge), scaled to 1600px and saved as WebP. Only the day's
// one is fetched.
import met10796 from '../../assets/paintings/met-10796.webp'
import met11310 from '../../assets/paintings/met-11310.webp'
import met11938 from '../../assets/paintings/met-11938.webp'
import met13349 from '../../assets/paintings/met-13349.webp'
import met435663 from '../../assets/paintings/met-435663.webp'
import met435983 from '../../assets/paintings/met-435983.webp'
import met436293 from '../../assets/paintings/met-436293.webp'
import met436294 from '../../assets/paintings/met-436294.webp'
import met436305 from '../../assets/paintings/met-436305.webp'
import met437429 from '../../assets/paintings/met-437429.webp'
import met441104 from '../../assets/paintings/met-441104.webp'
import met459092 from '../../assets/paintings/met-459092.webp'

export interface Painting {
  src: string
  title: string
  artist: string
  date: string
  /** The Met's object number, for the page about it. */
  metId: number
}

export const PAINTINGS: Painting[] = [
  { src: met11938, title: 'Still Life: Flowers and Fruit', artist: 'Severin Roesen', date: '1850–55', metId: 11938 },
  { src: met11310, title: 'Hudson River Scene', artist: 'John Frederick Kensett', date: '1857', metId: 11310 },
  { src: met436293, title: 'Still Life with Flowers and Fruit', artist: 'Henri Fantin-Latour', date: '1866', metId: 436293 },
  { src: met435983, title: 'River with a Distant Tower', artist: 'Camille Corot', date: '1865', metId: 435983 },
  { src: met441104, title: 'Still Life with Flowers and Prickly Pears', artist: 'Auguste Renoir', date: 'ca. 1885', metId: 441104 },
  { src: met10796, title: 'River Scene', artist: 'Asher Brown Durand', date: '1854', metId: 10796 },
  { src: met436294, title: 'Still Life with Pansies', artist: 'Henri Fantin-Latour', date: '1874', metId: 436294 },
  { src: met459092, title: 'Trees and Houses Near the Jas de Bouffan', artist: 'Paul Cézanne', date: '1885–86', metId: 459092 },
  { src: met437429, title: 'Still Life with Peaches', artist: 'Auguste Renoir', date: '1881', metId: 437429 },
  { src: met13349, title: 'Still Life: Peaches and Grapes', artist: 'John A. Woodside', date: 'ca. 1825', metId: 13349 },
  { src: met435663, title: 'Still Life with Lobster and Fruit', artist: 'Abraham van Beyeren', date: 'probably early 1650s', metId: 435663 },
  { src: met436305, title: 'Still Life', artist: 'Georg Flegel', date: 'probably ca. 1625–30', metId: 436305 },
]

/** The painting of the person's local day: the same all day, the next one tomorrow. */
export function paintingOf(day: Date): Painting {
  const days = Math.floor(Date.UTC(day.getFullYear(), day.getMonth(), day.getDate()) / 86_400_000)
  return PAINTINGS[days % PAINTINGS.length]
}

/** The page about the painting on The Met's site. */
export function metPage(p: Painting): string {
  return `https://www.metmuseum.org/art/collection/search/${p.metId}`
}
