import { useState } from 'react'
import { Field, RadioCard } from '@chakra-ui/react'
import { DEPLOY_TARGET_LABELS, type DeployTarget } from '@/domain/provisioning/types'

const DEPLOY_TARGET_OPTIONS: ReadonlyArray<{
  value: DeployTarget
  label: string
  description: string
}> = [
  {
    value: 'disk',
    label: DEPLOY_TARGET_LABELS.disk,
    description: 'Install the OS on the Server’s disks.',
  },
  {
    value: 'ram',
    label: DEPLOY_TARGET_LABELS.ram,
    description: 'Run from memory without changing disks.',
  },
]

interface DeployTargetFieldProps {
  value: DeployTarget
  onChange: (target: DeployTarget) => void
  disabled?: boolean
  label?: string
  helperText?: string
}

/**
 * Selects the canonical disk or RAM deployment intent with equal-width, consequence-oriented
 * cards. The full card is the radio target so pointer and keyboard behavior do not depend on
 * label length. Callers own template locking and map this domain value to their transport shape.
 */
export function DeployTargetField({
  value,
  onChange,
  disabled,
  label = 'Deploy mode',
  helperText,
}: DeployTargetFieldProps) {
  const [keyboardNavigation, setKeyboardNavigation] = useState(false)

  return (
    <Field.Root>
      <Field.Label>{label}</Field.Label>
      <RadioCard.Root
        aria-label={label}
        colorPalette="brand"
        value={value}
        disabled={disabled}
        className="sw-deployment-choice-grid"
        data-focus-modality={keyboardNavigation ? 'keyboard' : 'pointer'}
        onKeyDownCapture={() => setKeyboardNavigation(true)}
        onPointerDownCapture={() => setKeyboardNavigation(false)}
        onValueChange={(details) => {
          if (details.value === 'disk' || details.value === 'ram') onChange(details.value)
        }}
      >
        {DEPLOY_TARGET_OPTIONS.map((option) => (
          <RadioCard.Item key={option.value} value={option.value}>
            <RadioCard.ItemHiddenInput />
            <RadioCard.ItemControl className="sw-deployment-choice-card">
              <RadioCard.ItemContent className="sw-deployment-choice-card__content">
                <RadioCard.ItemText className="sw-deployment-choice-card__title">{option.label}</RadioCard.ItemText>
                <RadioCard.ItemDescription className="sw-deployment-choice-card__description">{option.description}</RadioCard.ItemDescription>
              </RadioCard.ItemContent>
              <RadioCard.ItemIndicator />
            </RadioCard.ItemControl>
          </RadioCard.Item>
        ))}
      </RadioCard.Root>
      {helperText && <Field.HelperText>{helperText}</Field.HelperText>}
    </Field.Root>
  )
}
