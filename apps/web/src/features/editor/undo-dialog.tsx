import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle,
} from '@/components/ui/dialog'
import type { Editor } from './use-editor'

export function UndoDialog({ editor: { question, answer } }: { editor: Editor }) {
  return (
    <Dialog open={question !== null} onOpenChange={(open) => !open && answer(false)}>
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle>Undo somebody else's work?</DialogTitle>
          <DialogDescription>{question?.text}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => answer(false)}>Cancel</Button>
          <Button onClick={() => answer(true)}>Undo</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
