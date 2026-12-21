import { SettingsIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Slider } from '@/components/ui/slider'
import { Switch } from '@/components/ui/switch'
import { MAX_RADIUS } from '@/world/chunks'
import type { WorldSettings } from '@/world/world'

export interface ViewerSettings extends WorldSettings {
  debug: boolean
}

const STORAGE_KEY = 'viewer.settings'

const DEFAULTS: ViewerSettings = { speed: 16, radius: 4, sensitivity: 10, fov: 70, fog: true, debug: true }

const SLIDERS: { key: Exclude<keyof WorldSettings, 'fog'>; label: string; min: number; max: number }[] = [
  { key: 'speed', label: 'Camera speed, blocks/s', min: 1, max: 100 },
  { key: 'sensitivity', label: 'Mouse sensitivity', min: 1, max: 30 },
  { key: 'fov', label: 'Field of view, degrees', min: 30, max: 110 },
  { key: 'radius', label: 'Render distance, chunks', min: 0, max: MAX_RADIUS },
]

const SWITCHES: { key: 'fog' | 'debug'; label: string }[] = [
  { key: 'fog', label: 'Fog at the render distance' },
  { key: 'debug', label: 'Debug window (F3)' },
]

export function loadSettings(): ViewerSettings {
  const settings = { ...DEFAULTS }
  try {
    const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}') as Partial<ViewerSettings>
    for (const { key, min, max } of SLIDERS) {
      const value = saved[key]
      if (Number.isInteger(value) && value! >= min && value! <= max) settings[key] = value!
    }
    for (const { key } of SWITCHES) {
      const value = saved[key]
      if (typeof value === 'boolean') settings[key] = value
    }
  } catch {
    // Broken settings are the same as no settings.
  }
  return settings
}

export function saveSettings(settings: ViewerSettings) {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(settings))
}

interface Props {
  settings: ViewerSettings
  onChange: (settings: ViewerSettings) => void
}

export function SettingsPopover({ settings, onChange }: Props) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="icon" aria-label="Settings" className="bg-background/85 dark:bg-background/85">
          <SettingsIcon />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="grid gap-5">
        {SLIDERS.map(({ key, label, min, max }) => (
          <div key={key} className="grid gap-3">
            <div className="flex justify-between text-sm">
              <Label>{label}</Label>
              <span className="tabular-nums">{settings[key]}</span>
            </div>
            <Slider
              aria-label={label} value={[settings[key]]} min={min} max={max}
              onValueChange={([value]) => onChange({ ...settings, [key]: value! })}
            />
          </div>
        ))}
        {SWITCHES.map(({ key, label }) => (
          <div key={key} className="flex items-center justify-between">
            <Label htmlFor={key}>{label}</Label>
            <Switch id={key} checked={settings[key]} onCheckedChange={(on) => onChange({ ...settings, [key]: on })} />
          </div>
        ))}
        <Button variant="outline" size="sm" onClick={() => onChange(DEFAULTS)}>Reset to defaults</Button>
      </PopoverContent>
    </Popover>
  )
}
