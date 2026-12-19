import type { InputState } from './state'

const CLICK_TOLERANCE = 4 // pixels

/** Looks around by dragging, or freely while the pointer is locked. Dragging works with touch too. */
export class PointerAdapter {
  private drag: { x: number; y: number } | null = null
  private start: { x: number; y: number } | null = null

  constructor(
    private readonly element: HTMLElement,
    private readonly input: InputState,
    private readonly onLockChange: (locked: boolean) => void,
    private readonly onClick: () => void,
  ) {
    element.addEventListener('pointerdown', this.onDown)
    element.addEventListener('pointermove', this.onMove)
    element.addEventListener('pointerup', this.onUp)
    element.addEventListener('pointercancel', this.onCancel)
    element.addEventListener('pointerleave', this.onLeave)
    document.addEventListener('pointerlockchange', this.onLock)
  }

  private get locked() {
    return document.pointerLockElement === this.element
  }

  async lock() {
    try {
      await this.element.requestPointerLock()
    } catch {
      // Browsers refuse a new lock for a second after Esc.
    }
  }

  private onLock = () => {
    this.drag = null
    this.input.pointer = this.locked ? { x: 0, y: 0 } : null
    this.onLockChange(this.locked)
  }

  private onDown = (e: PointerEvent) => {
    if (e.button !== 0 || !e.isPrimary) return
    if (this.locked) {
      this.onClick()
      return
    }
    // Otherwise the focus stays in a text field and the keys keep typing there.
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
    this.drag = this.start = { x: e.clientX, y: e.clientY }
    this.setPointer(e)
    this.element.setPointerCapture(e.pointerId)
  }

  private onMove = (e: PointerEvent) => {
    if (this.locked) {
      this.input.look.x += e.movementX
      this.input.look.y += e.movementY
      return
    }
    if (!e.isPrimary) return
    if (this.drag) {
      this.input.look.x += e.clientX - this.drag.x
      this.input.look.y += e.clientY - this.drag.y
      this.drag = { x: e.clientX, y: e.clientY }
    }
    this.setPointer(e)
  }

  private setPointer(e: PointerEvent) {
    const rect = this.element.getBoundingClientRect()
    this.input.pointer = {
      x: ((e.clientX - rect.left) / rect.width) * 2 - 1,
      y: 1 - ((e.clientY - rect.top) / rect.height) * 2,
    }
  }

  private onUp = (e: PointerEvent) => {
    const { start } = this
    this.onCancel()
    if (start && Math.hypot(e.clientX - start.x, e.clientY - start.y) <= CLICK_TOLERANCE) this.onClick()
  }

  private onCancel = () => {
    this.drag = this.start = null
  }

  private onLeave = () => {
    if (!this.locked) this.input.pointer = null
  }

  destroy() {
    this.element.removeEventListener('pointerdown', this.onDown)
    this.element.removeEventListener('pointermove', this.onMove)
    this.element.removeEventListener('pointerup', this.onUp)
    this.element.removeEventListener('pointercancel', this.onCancel)
    this.element.removeEventListener('pointerleave', this.onLeave)
    document.removeEventListener('pointerlockchange', this.onLock)
    if (this.locked) document.exitPointerLock()
  }
}
