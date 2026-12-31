/** The most BMCs one submission takes; the API runs at most this many mounts at once (boot-isos.md). */
export const MAX_BMCS_PER_MOUNT = 32

/**
 * Reads the BMC addresses a user typed or pasted, separated by new lines, spaces, or commas, in the
 * order given and without repeats (compared without case). It does not validate them: the API owns the
 * accepted forms and refuses each address by itself, so one typo does not hold back the others.
 */
export function parseBMCAddresses(text: string): string[] {
  const seen = new Set<string>()
  const addresses: string[] = []
  for (const address of text.split(/[\s,]+/)) {
    const key = address.toLowerCase()
    if (!address || seen.has(key)) continue
    seen.add(key)
    addresses.push(address)
  }
  return addresses
}
