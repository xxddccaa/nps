// A 10-character vkey is the server default, so showing even a few of its characters would give away
// a visible share of the secret. Only long keys keep their ends for recognition.
const FULL_MASK = '••••••••'
const REVEAL_MIN_LENGTH = 12

export const maskKey = (key) => {
  const value = typeof key === 'string' ? key : ''
  if (!value) return ''
  if (value.length < REVEAL_MIN_LENGTH) return FULL_MASK
  return `${value.slice(0, 2)}${FULL_MASK}${value.slice(-2)}`
}
