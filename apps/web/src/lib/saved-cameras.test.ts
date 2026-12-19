import { beforeEach, expect, test, vi } from 'vitest'
import { clearCameras, loadCamera, saveCamera, type CameraPose } from './saved-cameras'

const pose: CameraPose = { position: [1.5, 80, -20], yaw: 2, pitch: -0.5 }

beforeEach(() => {
  // Tests run in Node. Like in a browser, saved keys are own properties of the storage.
  const methods = {
    getItem(this: Record<string, string>, key: string) { return this[key] ?? null },
    setItem(this: Record<string, string>, key: string, value: string) { this[key] = value },
    removeItem(this: Record<string, string>, key: string) { delete this[key] },
  }
  vi.stubGlobal('localStorage', Object.create(methods))
})

test('every project has its own camera', () => {
  saveCamera('a', pose)
  expect(loadCamera('a')).toEqual(pose)
  expect(loadCamera('b')).toBeNull()
})

test('logging out forgets cameras and keeps settings', () => {
  localStorage.setItem('viewer.settings', '{}')
  saveCamera('a', pose)
  saveCamera('b', pose)
  clearCameras()
  expect(loadCamera('a')).toBeNull()
  expect(loadCamera('b')).toBeNull()
  expect(localStorage.getItem('viewer.settings')).toBe('{}')
})

test.each(['{', '{}', '[]', '{"position":[1,2],"yaw":0,"pitch":0}', '{"position":[1,2,null],"yaw":0,"pitch":0}'])(
  'ignores a broken position %s',
  (saved) => {
    localStorage.setItem('camera.a', saved)
    expect(loadCamera('a')).toBeNull()
  },
)
