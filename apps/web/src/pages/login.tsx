import { useState, type ComponentProps, type FormEvent } from 'react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { login, register } from '@/lib/api'

/** Accounts live in Keycloak, but its own pages are never shown: the API passes these forms to it. */
export function LoginPage({ onLogin }: { onLogin: () => void }) {
  const [signUp, setSignUp] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const value = (name: string) => String(form.get(name))
    setPending(true)
    setError(null)
    try {
      if (signUp) await register(value('name'), value('email'), value('password'))
      else await login(value('name'), value('password'))
      onLogin()
    } catch (e) {
      setError((e as Error).message)
      setPending(false)
    }
  }

  return (
    <main className="flex min-h-dvh items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle>litematic-ai</CardTitle>
          <CardDescription>
            {signUp ? 'Create an account to start building.' : 'Log in to open your projects.'}
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4">
          <form key={String(signUp)} onSubmit={submit} className="grid gap-4">
            {signUp ? (
              <>
                <Field
                  label="Name" name="name" autoComplete="username" autoFocus
                  minLength={3} maxLength={30} pattern="[a-zA-Z0-9_.\-]+"
                  title="Latin letters, digits, dots, dashes and underscores"
                />
                <Field label="E-mail" name="email" type="email" autoComplete="email" />
                <Field
                  label="Password" name="password" type="password" autoComplete="new-password"
                  minLength={8} placeholder="At least 8 characters"
                />
              </>
            ) : (
              <>
                <Field label="Name or e-mail" name="name" autoComplete="username" autoFocus />
                <Field label="Password" name="password" type="password" autoComplete="current-password" />
              </>
            )}
            {error && (
              <Alert variant="destructive">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}
            <Button type="submit" disabled={pending}>
              {signUp ? (pending ? 'Creating…' : 'Create account') : pending ? 'Logging in…' : 'Log in'}
            </Button>
          </form>
          <p className="text-center text-sm text-muted-foreground">
            {signUp ? 'Already have an account?' : 'No account yet?'}
            <Button
              type="button" variant="link" size="sm" className="px-1.5" disabled={pending}
              onClick={() => {
                setSignUp(!signUp)
                setError(null)
              }}
            >
              {signUp ? 'Log in' : 'Sign up'}
            </Button>
          </p>
        </CardContent>
      </Card>
    </main>
  )
}

function Field({ label, name, ...props }: ComponentProps<typeof Input> & { label: string; name: string }) {
  return (
    <div className="grid gap-2">
      <Label htmlFor={name}>{label}</Label>
      <Input id={name} name={name} required {...props} />
    </div>
  )
}
