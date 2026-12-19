import type { InputState } from './state'

const CONTROLS = new Set(['KeyW', 'KeyA', 'KeyS', 'KeyD', 'Space', 'ShiftLeft'])

export class KeyboardAdapter {
  private readonly pressed = new Set<string>()

  constructor(private readonly input: InputState) {
    window.addEventListener('keydown', this.onKeyDown)
    window.addEventListener('keyup', this.onKeyUp)
    window.addEventListener('blur', this.reset)
  }

  private onKeyDown = (e: KeyboardEvent) => {
    if (!CONTROLS.has(e.code) || e.ctrlKey || e.metaKey || e.altKey) return
    // Dialogs and inputs use the same keys.
    if (e.target instanceof Element && e.target.closest('input, textarea, [role=dialog]')) return
    e.preventDefault()
    this.pressed.add(e.code)
    this.update()
  }

  private onKeyUp = (e: KeyboardEvent) => {
    this.pressed.delete(e.code)
    this.update()
  }

  // The keyup event is lost when the window loses focus.
  private reset = () => {
    this.pressed.clear()
    this.update()
  }

  private update() {
    const axis = (plus: string, minus: string) => Number(this.pressed.has(plus)) - Number(this.pressed.has(minus))
    this.input.move = { x: axis('KeyD', 'KeyA'), y: axis('Space', 'ShiftLeft'), z: axis('KeyW', 'KeyS') }
  }

  destroy() {
    window.removeEventListener('keydown', this.onKeyDown)
    window.removeEventListener('keyup', this.onKeyUp)
    window.removeEventListener('blur', this.reset)
  }
}
