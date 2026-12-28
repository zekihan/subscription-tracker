type Fields = Record<string, unknown>;

/**
 * What the owner edited, compared with what the form showed at first. The rest
 * is left out, so that an open form writes nothing back over a newer
 * correction. `along` names what has to be sent with a field, such as the
 * currency with an amount.
 */
export function edited(now: Fields, before: Fields, along: Record<string, string[]> = {}): Fields {
  const changed = Object.keys(now).filter(key => JSON.stringify(now[key]) !== JSON.stringify(before[key]));
  const sent = new Set(changed.flatMap(key => [key, ...(along[key] ?? [])]));
  return Object.fromEntries([...sent].filter(key => key in now).map(key => [key, now[key]]));
}
