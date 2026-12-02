import { lazy, Suspense } from 'react'
import type { FeatureModule } from '..'

// Home is the chat. The chat's code (the composer and its parts) is its own
// chunk; the open conversation is another, loaded when the composer gets focus.
const ChatHome = lazy(() => import('./ChatHome'))

export const chatFeature: FeatureModule = {
  id: 'chat',
  routes: [
    {
      // One element for both paths, so the composer and the open
      // conversation stay mounted when the first message moves Home to /chat/{id}.
      element: (
        <Suspense fallback={null}>
          <ChatHome />
        </Suspense>
      ),
      children: [
        { index: true, element: <></> },
        { path: 'chat/:id', element: <></> },
      ],
    },
  ],
}
