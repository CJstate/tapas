// The connectors pi may use in the chat. Each connected account is on until
// the person turns it off in the composer; the ones turned off go with each
// message (connectorsOff), and pi leaves them alone while it answers. The
// choice is the browser's, kept across visits and shared by every
// conversation, as the model pick is (model.ts).
import { useSyncExternalStore } from 'react'
import { readStored, writeStored } from '../../lib/storage'

const KEY = 'tapas-chat-connectors-off'
/** A connector's slug, as the API takes it. */
const SLUG = /^[a-z][a-z0-9]{1,30}$/
/** The most connectors a message may turn off. */
const MAX = 100

function read(): string[] {
  try {
    const v: unknown = JSON.parse(readStored(KEY) ?? '[]')
    return Array.isArray(v) ? v.filter((s): s is string => typeof s === 'string' && SLUG.test(s)).slice(0, MAX) : []
  } catch {
    return []
  }
}

let off = read()
const watchers = new Set<() => void>()

function watch(fn: () => void) {
  watchers.add(fn)
  return () => {
    watchers.delete(fn)
  }
}

/** Turn a connector on or off for the chat, by its slug, from the next message on. */
export function setChatConnector(slug: string, on: boolean) {
  const next = off.filter((s) => s !== slug)
  if (!on && SLUG.test(slug)) next.push(slug)
  off = next.slice(-MAX)
  writeStored(KEY, JSON.stringify(off))
  for (const fn of watchers) fn()
}

/** The slugs of the connectors turned off for the chat. */
export function useConnectorsOff(): string[] {
  return useSyncExternalStore(watch, () => off)
}
