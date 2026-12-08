import { Badge } from '@chakra-ui/react'
import type { ReactNode } from 'react'

interface ResourceTagProps {
  children: ReactNode
  /** Optional accessible name for compact summaries such as a hidden-tag count. */
  ariaLabel?: string
  /**
   * The dense inventory form: a square, small-type label in the inventory classifier style, used
   * where tags sit under a Server's name and must stay quieter than the lifecycle badges beside it.
   */
  compact?: boolean
}

/**
 * Presents a user-authored resource Tag consistently across inventory,
 * detail, and editing surfaces.
 *
 * The blue treatment identifies user organization metadata, not lifecycle or
 * health. Interactive children, such as a remove button, keep responsibility
 * for their own accessible name and keyboard behavior.
 */
export function ResourceTag({ children, ariaLabel, compact = false }: ResourceTagProps) {
  return (
    <Badge
      className={compact ? 'sw-resource-tag sw-resource-tag--compact' : 'sw-resource-tag'}
      colorPalette="blue"
      variant="subtle"
      aria-label={ariaLabel}
    >
      {children}
    </Badge>
  )
}

