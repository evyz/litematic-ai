export interface CameraPose {
  position: [number, number, number]
  /** Radians. */
  yaw: number
  pitch: number
}

const PREFIX = 'camera.'

export function loadCamera(mapId: string): CameraPose | null {
  try {
    const pose = JSON.parse(localStorage.getItem(PREFIX + mapId) ?? 'null') as CameraPose | null
    if (!pose || pose.position.length !== 3) return null
    return [...pose.position, pose.yaw, pose.pitch].every(Number.isFinite) ? pose : null
  } catch {
    return null // a broken position is the same as no position
  }
}

export function saveCamera(mapId: string, pose: CameraPose) {
  localStorage.setItem(PREFIX + mapId, JSON.stringify(pose))
}

export function clearCameras() {
  for (const key of Object.keys(localStorage)) {
    if (key.startsWith(PREFIX)) localStorage.removeItem(key)
  }
}
