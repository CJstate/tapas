import type { FeatureModule } from '..'
import { Home } from './Home'

// Home, the first screen: the daily brief.
export const homeFeature: FeatureModule = {
  id: 'home',
  routes: [{ index: true, element: <Home /> }],
}
