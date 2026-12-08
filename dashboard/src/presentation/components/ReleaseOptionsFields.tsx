import { Stack } from '@chakra-ui/react'
import type { ReleaseOptionsValue } from './releaseOptions'
import { Alert } from '@/presentation/components/ui/alert'
import { Checkbox } from '@/presentation/components/ui/checkbox'

interface ReleaseOptionsFieldsProps {
  /** Namespaces the control ids so two instances never collide when both are mounted. */
  idPrefix: string
  value: ReleaseOptionsValue
  onChange: (value: ReleaseOptionsValue) => void
  /** When false the provider exposes no configurable disk erasure and the group is hidden. */
  supportsReleaseOptions?: boolean
  /** When false static-IP cleanup is not offered and the unbind control is disabled. */
  supportsNetworkConfiguration?: boolean
  /**
   * Disables every control, on top of each control's own condition, while the caller's request is
   * in flight, so the submitted choice cannot change under it. The explanations stay readable.
   */
  disabled?: boolean
}

/** Human explanation of the current erase choice; status is never conveyed by colour alone. */
function eraseExplanation(value: ReleaseOptionsValue): string {
  if (value.erase && value.secureErase && value.quickErase) {
    return 'Quick erase is used only if secure erase is unavailable.'
  }
  if (value.erase && value.secureErase) {
    return 'Release may fail if a disk does not support secure erase.'
  }
  if (value.erase && value.quickErase) {
    return 'Quick erase wipes only the beginning and end of each disk. It is not secure.'
  }
  if (value.erase) {
    return 'Overwriting all disks can take a long time.'
  }
  return 'Release will not wipe disks.'
}

/**
 * Renders the disk-erasure and static-IP cleanup choices for a release.
 *
 * Fully controlled: the caller owns the value and submits it, so the same UI serves
 * both the Server Release dialog and the platform uninstall dialog. Turning erase
 * off also clears the erase modes so a caller cannot submit an inconsistent
 * combination. Each choice is mirrored by an inline explanation, so the effect is
 * always described in text. `disabled` locks every control while the caller submits.
 */
export function ReleaseOptionsFields({
  idPrefix,
  value,
  onChange,
  supportsReleaseOptions = true,
  supportsNetworkConfiguration = true,
  disabled = false,
}: ReleaseOptionsFieldsProps) {
  const changeErase = (checked: boolean) =>
    onChange(
      checked
        ? { ...value, erase: true }
        : { ...value, erase: false, secureErase: false, quickErase: false },
    )

  return (
    <Stack gap="4">
      {supportsReleaseOptions ? (
        <>
          <Checkbox id={`${idPrefix}-erase-disks`} checked={value.erase} disabled={disabled} onCheckedChange={changeErase}>
            Erase disks
          </Checkbox>
          <Stack gap="3" ps="6">
            <Checkbox
              id={`${idPrefix}-secure-erase`}
              checked={value.secureErase}
              disabled={disabled || !value.erase}
              onCheckedChange={(checked) => onChange({ ...value, secureErase: checked })}
            >
              Secure erase
            </Checkbox>
            <Checkbox
              id={`${idPrefix}-quick-erase`}
              checked={value.quickErase}
              disabled={disabled || !value.erase}
              onCheckedChange={(checked) => onChange({ ...value, quickErase: checked })}
            >
              {value.secureErase ? 'Quick erase fallback' : 'Quick erase'}
            </Checkbox>
          </Stack>
          <Alert
            status={value.erase ? 'warning' : 'info'}
            title={value.erase ? 'Disk erasure enabled' : 'Disk contents will be retained'}
          >
            {eraseExplanation(value)}
          </Alert>
        </>
      ) : (
        <Alert status="info" title="Disk erasure options unavailable">
          Release is available, but you cannot choose how disks are erased.
        </Alert>
      )}
      <Checkbox
        id={`${idPrefix}-unbind-static-ips`}
        checked={value.unbindStaticIPs}
        disabled={disabled || !supportsNetworkConfiguration}
        onCheckedChange={(checked) => onChange({ ...value, unbindStaticIPs: checked })}
      >
        Remove static IPs
      </Checkbox>
      <Alert
        status={value.unbindStaticIPs ? 'warning' : 'info'}
        title={value.unbindStaticIPs ? 'Static IP cleanup enabled' : 'Network configuration will be retained'}
      >
        {value.unbindStaticIPs
          ? 'Once Ready, only unchanged pre-release Static links are removed. Other links and newer changes stay.'
          : 'All network links stay.'}
      </Alert>
    </Stack>
  )
}
