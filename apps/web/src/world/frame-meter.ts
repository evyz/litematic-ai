const WINDOW = 5000

interface Sample {
  at: number
  value: number
}

export interface FrameStats {
  fps: number
  /** FPS of the slowest one percent of frames. */
  low: number
  /** Milliseconds of JavaScript in a frame. */
  cpu: number
  /** Milliseconds of drawing in a frame, null if the browser does not tell. The refresh rate of the screen does not limit it. */
  gpu: number | null
}

/** Measures frames over the last five seconds. CPU and GPU times are medians. */
export class FrameMeter {
  private readonly timer: { TIME_ELAPSED_EXT: number; GPU_DISJOINT_EXT: number } | null
  private frames: Sample[] = []
  private cpu: Sample[] = []
  private gpu: Sample[] = []
  private last: number | null = null
  private started = 0
  private measuring = false
  private query: WebGLQuery | null = null

  constructor(private readonly gl: WebGL2RenderingContext) {
    this.timer = gl.getExtension('EXT_disjoint_timer_query_webgl2')
    document.addEventListener('visibilitychange', this.pause)
  }

  /** Call before anything else in a frame. */
  begin() {
    const now = Number(document.timeline.currentTime)
    if (this.last !== null && now > this.last) this.add(this.frames, now - this.last)
    this.last = now
    this.started = performance.now()

    this.readQuery()
    if (!this.timer || this.query) return
    this.query = this.gl.createQuery()
    if (!this.query) return
    this.gl.beginQuery(this.timer.TIME_ELAPSED_EXT, this.query)
    this.measuring = true
  }

  /** Call after the frame is drawn. */
  end() {
    if (this.measuring) this.gl.endQuery(this.timer!.TIME_ELAPSED_EXT)
    this.measuring = false
    this.add(this.cpu, performance.now() - this.started)
  }

  read(): FrameStats {
    const frames = this.sorted(this.frames)
    const total = frames.reduce((sum, value) => sum + value, 0)
    const slow = frames.slice(-Math.ceil(frames.length / 100))
    const gpu = this.sorted(this.gpu)
    return {
      fps: frames.length ? (1000 * frames.length) / total : 0,
      low: slow.length ? (1000 * slow.length) / slow.reduce((sum, value) => sum + value, 0) : 0,
      cpu: median(this.sorted(this.cpu)),
      gpu: gpu.length ? median(gpu) : null,
    }
  }

  dispose() {
    document.removeEventListener('visibilitychange', this.pause)
    if (this.query) this.gl.deleteQuery(this.query)
    this.query = null
  }

  /** The result comes some frames later, so not every frame is measured. */
  private readQuery() {
    const { gl, query, timer } = this
    if (!query || !timer || !gl.getQueryParameter(query, gl.QUERY_RESULT_AVAILABLE)) return
    if (!gl.getParameter(timer.GPU_DISJOINT_EXT)) this.add(this.gpu, gl.getQueryParameter(query, gl.QUERY_RESULT) / 1e6)
    gl.deleteQuery(query)
    this.query = null
  }

  /** A hidden tab draws nothing, that is not a slow frame. */
  private pause = () => {
    this.last = null
  }

  private add(samples: Sample[], value: number) {
    const at = performance.now()
    samples.push({ at, value })
    while (samples[0]!.at < at - WINDOW) samples.shift()
  }

  private sorted(samples: Sample[]) {
    const since = performance.now() - WINDOW
    return samples.filter((s) => s.at >= since).map((s) => s.value).sort((a, b) => a - b)
  }
}

const median = (sorted: number[]) => sorted[Math.floor(sorted.length / 2)] ?? 0
