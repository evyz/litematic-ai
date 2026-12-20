import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'

interface Props {
  text: React.ReactNode
  /** One element that can hold a ref, usually a button. */
  children: React.ReactElement
  side?: 'top' | 'right' | 'bottom' | 'left'
}

/** A tooltip on hover and focus, instead of the title attribute of the browser. */
export function Hint({ text, children, side }: Props) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side={side}>{text}</TooltipContent>
    </Tooltip>
  )
}
