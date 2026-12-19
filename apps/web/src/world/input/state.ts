/** What the player wants, no matter which device it comes from. */
export class InputState {
  /** Right, up, forward: -1, 0 or 1. */
  move = { x: 0, y: 0, z: 0 }
  /** Look movement in pixels since the last frame. */
  look = { x: 0, y: 0 }
  /** Cursor from -1 to 1 on both axes, null when it is outside of the canvas. */
  pointer: { x: number; y: number } | null = null
}
