type Vec3 = [number, number, number]

export interface Hit {
  block: Vec3
  /** The empty cell in front of the block. Null when the ray starts inside of the block. */
  before: Vec3 | null
}

/** Walks the block grid along a ray and returns the first block for which isSolid is true. */
export function raycast(
  origin: Vec3,
  direction: Vec3,
  maxDistance: number,
  isSolid: (x: number, y: number, z: number) => boolean,
): Hit | null {
  const cell = origin.map(Math.floor) as Vec3
  const step = direction.map(Math.sign) as Vec3
  const delta = direction.map((d) => Math.abs(1 / d)) as Vec3
  // Distance along the ray to the next cell border on each axis.
  const next = origin.map((o, i) => {
    if (step[i] === 0) return Infinity
    return (step[i]! > 0 ? Math.floor(o) + 1 - o : o - Math.floor(o)) * delta[i]!
  }) as Vec3

  let before: Vec3 | null = null
  for (let distance = 0; distance <= maxDistance; ) {
    if (isSolid(...cell)) return { block: cell, before }
    before = [...cell]
    const axis = next[0] < next[1] ? (next[0] < next[2] ? 0 : 2) : next[1] < next[2] ? 1 : 2
    distance = next[axis]
    next[axis] += delta[axis]
    cell[axis] += step[axis]
  }
  return null
}
