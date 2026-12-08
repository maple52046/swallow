import { useCallback, useState } from 'react'
import { Button, Field, HStack, Input, Stack, Text } from '@chakra-ui/react'
import { useApp } from '@/di/AppProvider'
import type { ProvisionerSubnet } from '@/domain/provisioning/types'
import type { Integration } from '@/domain/site/types'
import { AsyncSection } from '@/presentation/components/AsyncSection'
import { ConvergenceStatus } from '@/presentation/components/convergence/ConvergenceStatus'
import { describeConvergence, isSettling } from '@/presentation/components/convergence/convergencePresentation'
import { EmptyState } from '@/presentation/components/EmptyState'
import { FailureMessage } from '@/presentation/components/FailureMessage'
import { failureOf, type DisplayedFailure } from '@/presentation/components/failure'
import { useToast } from '@/presentation/components/toast/toastContext'
import { Alert } from '@/presentation/components/ui/alert'
import { useAsyncData } from '@/presentation/hooks/useAsyncData'
import { useSettlingRefresh } from '@/presentation/hooks/useSettlingRefresh'
import { ProvisionerLiveSettingSection } from './ProvisionerLiveSettingSection'
import { formatDnsServerList, parseDnsServerList } from './subnetDnsForm'

interface ProvisionerSubnetDnsSectionProps {
  /** The stored MAAS provisioner Integration whose settings page shows this tab. */
  integration: Pick<Integration, 'id' | 'hasCredential'>
}

/**
 * The Subnet DNS tab of a MAAS provisioner's Integration settings page (contract
 * provisioner-subnet-dns.md, decision 058): per subnet, the DNS servers MAAS gives machines
 * deployed there with an Automatic or Static address.
 *
 * The subnets are MAAS's and are read live when the tab opens; each subnet's DNS servers are
 * desired state swallow keeps (decision 071), saved by the subnet's own **Save DNS** button, never by
 * the General or Connection Save, and applied to MAAS by the backend. Each subnet also says in words
 * whether MAAS runs its DHCP, because that decides whether the setting matters: on a site-DHCP
 * subnet DHCP deployments take DNS from the site server instead.
 */
export function ProvisionerSubnetDnsSection({ integration }: ProvisionerSubnetDnsSectionProps) {
  return (
    <ProvisionerLiveSettingSection
      integration={integration}
      id="integration-subnet-dns"
      title="Subnet DNS"
      description="DNS for Automatic and Static deployments; DHCP deployments use DNS from DHCP."
      credentialNeededFor="view or change subnet DNS"
    >
      <LiveSubnets integrationId={integration.id} />
    </ProvisionerLiveSettingSection>
  )
}

/**
 * Reads the subnet catalog once per mount (re-read when the Integration changes). A 404 means the
 * Integration was deleted meanwhile and renders as unavailable, not as a fault; a provisioner
 * without subnets renders the shared empty state.
 *
 * Attached subnets, and any subnet that already has DNS servers (so a configured setting is never
 * tucked away), are listed first; the rest — host-internal networks MAAS recorded from enrolled
 * hosts, which can be one per host on a container or Kubernetes fleet — sit in a collapsed
 * disclosure that still lets a user edit them.
 */
function LiveSubnets({ integrationId }: { integrationId: string }) {
  const { provisioning } = useApp()
  const subnets = useAsyncData(() => provisioning.listProvisionerSubnets(integrationId), [provisioning, integrationId])
  return (
    <AsyncSection
      state={subnets}
      loadingRows={3}
      unavailableTitle="Subnet DNS unavailable"
      unavailableHint="Refresh the Integrations list."
    >
      {(list) => {
        if (list.length === 0) {
          return <EmptyState title="No subnets" message="Check the Provisioner’s network settings." />
        }
        const configured = (subnet: ProvisionerSubnet) => subnet.spec.dnsServers.length > 0 || subnet.status.dnsServers.length > 0
        const primary = list.filter((subnet) => subnet.attached || configured(subnet))
        const other = list.filter((subnet) => !subnet.attached && !configured(subnet))
        return (
          <Stack gap="4">
            {primary.length > 0 ? (
              <ul className="sw-subnet-dns-list" aria-label="Subnets">
                {primary.map((subnet) => (
                  <SubnetDnsRow key={subnet.id} integrationId={integrationId} subnet={subnet} />
                ))}
              </ul>
            ) : (
              <Text fontSize="sm" color="fg.muted">
                No subnets are attached to deployment infrastructure yet.
              </Text>
            )}
            {other.length > 0 && (
              <details className="sw-subnet-dns-other">
                <summary>Other subnets ({other.length})</summary>
                <Text fontSize="sm" color="fg.muted">
                  Deployments do not use these subnets.
                </Text>
                <ul className="sw-subnet-dns-list" aria-label="Other subnets">
                  {other.map((subnet) => (
                    <SubnetDnsRow key={subnet.id} integrationId={integrationId} subnet={subnet} />
                  ))}
                </ul>
              </details>
            )}
          </Stack>
        )
      }}
    </AsyncSection>
  )
}

/**
 * One subnet's editable DNS servers. `saved` is the subnet as last read or saved, so "Not saved yet"
 * compares the user's text with the spec rather than with the opening state; text that reads as
 * the same list (other separators or spacing) is not a change. The status line says whether MAAS
 * holds the spec and what MAAS reports; while a saved change is still being applied, the subnet list
 * is re-read quietly and this row takes its subnet from it until it settles.
 */
function SubnetDnsRow({ integrationId, subnet }: { integrationId: string; subnet: ProvisionerSubnet }) {
  const { provisioning } = useApp()
  const { showToast } = useToast()
  const [saved, setSaved] = useState(subnet)
  const [text, setText] = useState(formatDnsServerList(subnet.spec.dnsServers))
  const [applying, setApplying] = useState(false)
  const [error, setError] = useState<DisplayedFailure | null>(null)

  const settling = isSettling(describeConvergence(saved.status.conditions, saved.generation).state)
  const refresh = useCallback(async () => {
    const latest = (await provisioning.listProvisionerSubnets(integrationId)).find((item) => item.id === subnet.id)
    if (latest) setSaved(latest)
  }, [provisioning, integrationId, subnet.id])
  useSettlingRefresh(settling, refresh)

  const parsed = parseDnsServerList(text)
  const dirty = parsed.servers === null || formatDnsServerList(parsed.servers) !== formatDnsServerList(saved.spec.dnsServers)
  const canApply = parsed.servers !== null && dirty && !applying
  const inputId = `subnet-dns-${subnet.id}`
  // MAAS names a subnet after its CIDR unless a user renamed it; only a real name adds a line.
  const name = subnet.name && subnet.name !== subnet.cidr ? subnet.name : ''

  const apply = async () => {
    if (!canApply || parsed.servers === null) return
    setApplying(true)
    setError(null)
    try {
      const result = await provisioning.setProvisionerSubnetDnsServers(integrationId, subnet.id, parsed.servers)
      setSaved(result)
      setText(formatDnsServerList(result.spec.dnsServers))
      showToast({
        tone: 'success',
        title: `DNS saved for ${result.cidr}`,
        description: 'New Automatic and Static deployments use these DNS servers once applied.',
      })
    } catch (caught) {
      setError(failureOf(caught, 'The DNS servers could not be saved.'))
    } finally {
      setApplying(false)
    }
  }

  const observedSummary = saved.status.dnsServers.length > 0 ? formatDnsServerList(saved.status.dnsServers) : 'Provisioner default'

  return (
    <li className="sw-subnet-dns-row">
      <Stack gap="0.5" className="sw-subnet-dns-row__identity">
        <Text fontWeight="semibold" className="sw-mono">
          {subnet.cidr}
        </Text>
        {name && <Text fontSize="sm">{name}</Text>}
        <Text fontSize="sm" color="fg.muted">
          {subnet.provisionerDhcp ? 'DHCP: Provisioner' : 'DHCP: Site, if configured'}
          {subnet.gatewayAddress ? ` · Gateway ${subnet.gatewayAddress}` : ''}
        </Text>
      </Stack>
      <Stack gap="2" className="sw-subnet-dns-row__editor">
        {error && (
          <Alert status="error" title="DNS servers could not be saved">
            <FailureMessage failure={error} />
          </Alert>
        )}
        <Field.Root invalid={parsed.problem !== null}>
          <Field.Label htmlFor={inputId}>DNS servers for {subnet.cidr}</Field.Label>
          {/* The rule sits above the field so an error below it never hides the instructions; as a
              helper text it is still announced with the input. */}
          <Field.HelperText mt="0" mb="1">
            Up to 8 IP addresses, comma- or space-separated; blank uses the Provisioner default.
          </Field.HelperText>
          <Input
            id={inputId}
            value={text}
            placeholder="Provisioner default"
            disabled={applying}
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => setText(event.target.value)}
            onKeyDown={(event) => {
              // Enter saves this subnet's DNS, which is what a user typing an address means;
              // the default is suppressed so no enclosing form ever submits instead.
              if (event.key !== 'Enter') return
              event.preventDefault()
              void apply()
            }}
          />
          {parsed.problem !== null && <Field.ErrorText>{parsed.problem}</Field.ErrorText>}
        </Field.Root>
        <HStack justify="space-between" align="flex-start" gap="3" wrap="wrap">
          <Stack gap="1" role="status">
            {dirty ? (
              <Text fontSize="sm">Not saved yet.</Text>
            ) : (
              <ConvergenceStatus conditions={saved.status.conditions} generation={saved.generation} />
            )}
            <Text fontSize="sm" color="fg.muted">
              Current DNS: {observedSummary}.
            </Text>
          </Stack>
          <Button type="button" size="sm" colorPalette="brand" variant="outline" loading={applying} disabled={!canApply} onClick={() => void apply()}>
            Save DNS
          </Button>
        </HStack>
      </Stack>
    </li>
  )
}
