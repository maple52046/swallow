import { expect, test, type Locator, type Page } from 'playwright/test'
import type { BootISOMount } from '@/domain/provisioning/types'
import { installApiFixtures } from './fixtures'

// Server Enrollment (decision 053): Add servers guides a user one question at a time to the
// one action that adds a Server, and the list says when hardware inspection needs attention.

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('swallow.appearance', 'light')
  })
})

/** Opens Add servers on the external-DHCP step of site-a and returns the dialog. */
async function openBootISOStep(page: Page) {
  await page.getByRole('button', { name: 'Add servers' }).first().click()
  const dialog = page.getByRole('dialog', { name: 'Add servers' })
  await dialog.getByRole('button', { name: /No, boot it from PXE/ }).click()
  await dialog.getByRole('button', { name: /External DHCP/ }).click()
  await expect(dialog.getByRole('tab', { name: 'Redfish' })).toBeVisible()
  return dialog
}

async function fillAccount(dialog: Locator) {
  await dialog.getByRole('textbox', { name: /^BMC user/ }).fill('root')
  await dialog.getByLabel(/^BMC password/).fill('bmc-secret')
}

/** Makes the page read its Servers again, as the stream does when one appears or leaves. */
async function rereadServers(page: Page) {
  await page.evaluate(() => {
    const sources = (window as typeof window & {
      __serverEventSources?: Array<{ emitMessage: (data: string) => void }>
    }).__serverEventSources
    sources?.at(-1)?.emitMessage(JSON.stringify({ type: 'removed', id: 'srv-none' }))
  })
}

test('external DHCP: the Boot ISO can still be mounted by hand', async ({ page }) => {
  await installApiFixtures(page, { fleetSize: 0 })
  await page.goto('/servers?site=site-a')
  await expect(page.getByText('No servers yet')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Review integrations' })).toHaveCount(0)
  const dialog = await openBootISOStep(page)

  // Only the current Site provisioner's Boot ISO is offered.
  const isoURL = 'http://192.0.2.1/boot-media/ipxe/iso-taipei/swallow-ipxe.iso'
  await dialog.getByRole('tab', { name: 'BMC console' }).click()
  await expect(dialog.getByRole('textbox', { name: 'Boot ISO URL' })).toHaveValue(isoURL)

  // The commands are folded, and take the address and the user from the form but never the password.
  await dialog.getByRole('tab', { name: 'Redfish' }).click()
  const commands = dialog.getByLabel('Redfish commands', { exact: true })
  await expect(commands).toHaveCount(0)
  await dialog.getByRole('textbox', { name: /^BMC addresses/ }).fill('10.0.0.50')
  await fillAccount(dialog)
  await dialog.getByRole('button', { name: 'Swallow cannot reach the BMC?' }).click()
  await expect(commands).toContainText("BMC='https://10.0.0.50'")
  await expect(commands).toContainText(`"Image":"${isoURL}"`)
  await expect(commands).toContainText("curl -sk -u 'root' -X PATCH")
  await expect(commands).not.toContainText('bmc-secret')
  await expect(dialog.getByText('Waiting for the server to appear…')).toBeVisible()
})

test('external DHCP: swallow mounts the Boot ISO on one BMC and recognizes its Server', async ({ page }) => {
  const mounts: BootISOMount[] = []
  const requests: Array<{ isoId: string; body: Record<string, unknown> }> = []
  const withheldServerIds = new Set(['srv-1', 'srv-2'])
  await installApiFixtures(page, {
    fleetSize: 2, withheldServerIds, bootISOMounts: mounts,
    onBootISOMountRequest: (isoId, body) => requests.push({ isoId, body }),
  })
  await page.goto('/servers?site=site-a')
  await expect(page.getByText('No servers yet')).toBeVisible()
  const dialog = await openBootISOStep(page)

  const submit = dialog.getByRole('button', { name: 'Mount and boot', exact: true })
  await expect(submit).toBeDisabled()
  await dialog.getByRole('textbox', { name: /^BMC addresses/ }).fill('https://10.0.0.50')
  await fillAccount(dialog)
  await submit.click()

  const machine = dialog.getByRole('group', { name: '10.0.0.50' })
  await expect(machine).toContainText('Step 1 of 6: Check the BMC')
  expect(requests).toEqual([{ isoId: 'iso-taipei', body: { bmcAddress: 'https://10.0.0.50', username: 'root', password: 'bmc-secret', restartRunning: false } }])
  await expect(dialog.getByRole('textbox', { name: /^BMC addresses/ })).toHaveValue('')

  const at = new Date().toISOString()
  Object.assign(mounts[0], { phase: 'settling', phaseStartedAt: at, phaseEndsAt: new Date(Date.now() + 180_000).toISOString() })
  await expect(machine).toContainText('Step 3 of 6: Let the BMC settle the mount')
  await expect(machine).toContainText(/left/)

  // The machine enrolls as srv-1, which swallow recognizes; srv-2 was booted some other way.
  withheldServerIds.clear()
  Object.assign(mounts[0], { status: 'succeeded', phase: 'restarting', phaseEndsAt: null, appliedAt: at, finishedAt: at, serverId: 'srv-1' })
  await rereadServers(page)
  await expect(machine).toContainText('Enrolled')
  await expect(machine.getByRole('link', { name: 'gpu-node-01' })).toHaveAttribute('href', /\/servers\/srv-1\/summary/)
  await expect(dialog.getByText('Boot Media enabled')).toHaveCount(1)
  await expect(dialog.getByRole('link', { name: 'Enable Boot Media' })).toHaveAttribute('href', /\/servers\/srv-2\/summary/)
  await expect(dialog.getByText('Inspection restarts the server. Enable Boot Media first, so that it boots from the ISO again.')).toBeVisible()

  // Going back forgets the finished mount, not that Boot Media is on.
  await dialog.getByRole('button', { name: 'Back' }).click()
  await dialog.getByRole('button', { name: /External DHCP/ }).click()
  await expect(dialog.getByRole('tab', { name: 'Redfish' })).toBeVisible()
  await expect(machine).toHaveCount(0)
  await expect(dialog.getByText('Boot Media enabled')).toHaveCount(1)
})

test('external DHCP: several BMCs share one account, and each succeeds or fails by itself', async ({ page }) => {
  const mounts: BootISOMount[] = []
  const requests: Record<string, unknown>[] = []
  await installApiFixtures(page, {
    fleetSize: 0, bootISOMounts: mounts,
    bootISOMountErrors: { '10.0.0.500': { status: 400, code: 'validation_error', message: 'invalid boot ISO mount: the BMC address must be a host, host:port, or https://host[:port]' } },
    onBootISOMountRequest: (_isoId, body) => requests.push(body),
  })
  await page.goto('/servers?site=site-a')
  const dialog = await openBootISOStep(page)
  await dialog.getByRole('textbox', { name: /^BMC addresses/ }).fill('10.0.0.50\n10.0.0.51, 10.0.0.50\n\n10.0.0.500')
  await fillAccount(dialog)
  await dialog.getByRole('button', { name: 'Mount and boot 3 servers' }).click()

  await expect(dialog.getByRole('group', { name: '10.0.0.500' })).toContainText('Not started')
  await expect(dialog.getByRole('group', { name: '10.0.0.500' })).toContainText('the BMC address must be a host')
  await expect(dialog.getByRole('group', { name: '10.0.0.50', exact: true })).toContainText('Mounting')
  expect(requests.map((body) => body.bmcAddress).sort()).toEqual(['10.0.0.50', '10.0.0.500', '10.0.0.51'])
  // The refused address comes first, then the others in the order given.
  const addressesShown = () => dialog.getByRole('group', { name: 'Machines' }).getByRole('group').evaluateAll((rows) => rows.map((row) => row.getAttribute('aria-label')))
  expect(await addressesShown()).toEqual(['10.0.0.500', '10.0.0.50', '10.0.0.51'])

  const at = new Date().toISOString()
  Object.assign(mounts.find((mount) => mount.bmcAddress === '10.0.0.50')!, { status: 'succeeded', phase: 'restarting', appliedAt: at, finishedAt: at })
  Object.assign(mounts.find((mount) => mount.bmcAddress === '10.0.0.51')!, {
    status: 'failed', finishedAt: at, error: { code: 'host_running', message: 'The machine is not powered off. Power it off, or agree to restart it.' },
  })
  const running = dialog.getByRole('group', { name: '10.0.0.51' })
  await expect(running).toContainText('The machine is not powered off.')
  await expect(dialog.getByRole('group', { name: '10.0.0.50', exact: true })).toContainText('It appears below once it enrolls.')
  await expect(dialog.getByRole('button', { name: 'Retry 10.0.0.50', exact: true })).toHaveCount(0)

  // A retry repeats only that BMC, with what the form says now, and takes over its row.
  await dialog.getByText('Restart servers that are already on').click()
  await expect(dialog.getByText('Anything running on them stops without a clean shutdown.')).toBeVisible()
  await dialog.getByRole('button', { name: 'Retry 10.0.0.51' }).click()
  await expect(running).toHaveCount(1)
  await expect(running).toContainText('Step 1 of 6')
  expect(await addressesShown()).toEqual(['10.0.0.500', '10.0.0.50', '10.0.0.51'])
  expect(requests.at(-1)).toEqual({ bmcAddress: '10.0.0.51', username: 'root', password: 'bmc-secret', restartRunning: true })
  expect(requests).toHaveLength(4)
})

test('external DHCP: a running mount is shown again after the dialog was closed, the account is not', async ({ page }) => {
  await installApiFixtures(page, { fleetSize: 0 })
  await page.goto('/servers?site=site-a')
  const dialog = await openBootISOStep(page)
  await dialog.getByRole('textbox', { name: /^BMC addresses/ }).fill('10.0.0.50')
  await fillAccount(dialog)
  await dialog.getByRole('button', { name: 'Mount and boot', exact: true }).click()
  await expect(dialog.getByRole('group', { name: '10.0.0.50' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Close', exact: true }).last().click()
  await expect(dialog).toHaveCount(0)

  await openBootISOStep(page)
  await expect(dialog.getByRole('group', { name: '10.0.0.50' })).toContainText('Mounting')
  await expect(dialog.getByRole('textbox', { name: /^BMC user/ })).toHaveValue('')
  await expect(dialog.getByLabel(/^BMC password/)).toHaveValue('')

  // One submission takes as many BMCs as the API runs at once.
  await fillAccount(dialog)
  await dialog.getByRole('textbox', { name: /^BMC addresses/ }).fill(Array.from({ length: 33 }, (_, index) => `10.0.1.${index + 1}`).join('\n'))
  await expect(dialog.getByText('Enter at most 32 addresses at a time; there are 33.')).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Mount and boot 33 servers' })).toBeDisabled()
})

test('keeping the OS shows one command that downloads swallow from this console', async ({ page }) => {
  const swallowUrls: string[] = []
  await installApiFixtures(page, { fleetSize: 0, onEnrollmentRequest: (_method, _path, swallowUrl) => swallowUrls.push(swallowUrl) })
  await page.goto('/servers?site=site-a')
  await page.getByRole('button', { name: 'Add servers' }).first().click()
  const dialog = page.getByRole('dialog', { name: 'Add servers' })

  await dialog.getByRole('button', { name: /Yes, keep its OS/ }).click()
  // The Site's only provisioner is resolved without another choice.
  const origin = new URL(page.url()).origin
  const bundleCommand = `curl -fsSL '${origin}/downloads/swallow-enroll.sh' | sudo sh -s -- --provisioner=maas --endpoint 'https://maas.example/MAAS' --token 'consumer-maas-a:token:secret'`
  const command = dialog.getByLabel('Enrollment command', { exact: true })
  await expect(command).toHaveText(bundleCommand)
  await expect(dialog.getByText('Keep this command private: it contains an API key.')).toBeVisible()
  expect(swallowUrls).toEqual([origin])

  // Registration leaves the server without a power driver; the opt-in BMC setup is one more flag.
  const bmc = dialog.getByRole('checkbox', { name: 'Configure BMC' })
  await expect(bmc).not.toBeChecked()
  await expect(dialog.getByText('Set Power Configuration after enrollment if you leave this off.')).toBeVisible()
  await dialog.getByText('Configure BMC').click()
  await expect(bmc).toBeChecked()
  await expect(command).toHaveText(`${bundleCommand} --configure-bmc`)
  await expect(dialog.getByText('Requires ipmitool and sets up an IPMI user without switching power.')).toBeVisible()
  expect(swallowUrls).toEqual([origin])
})

test('libvirt virtual machines are enrolled by name from their hypervisor (experimental)', async ({ page }) => {
  const requests: Record<string, unknown>[] = []
  await installApiFixtures(page, { onVirtualMachineEnrollmentRequest: (body) => requests.push(body) })
  await page.goto('/servers?site=site-a')
  await page.getByRole('button', { name: 'Add servers' }).first().click()
  const dialog = page.getByRole('dialog', { name: 'Add servers' })

  await dialog.getByRole('button', { name: /It is a libvirt virtual machine/ }).click()
  await dialog.getByRole('combobox', { name: 'Hypervisor' }).click()
  await dialog.getByRole('option', { name: 'gpu-node-01 (192.168.40.21)' }).click()
  await dialog.getByRole('button', { name: 'List virtual machines' }).click()

  const machines = dialog.getByRole('group', { name: 'Virtual machines' })
  await expect(machines).toContainText('Read as ubuntu.')
  await expect(machines).toContainText('52:54:00:af:de:01')
  // A domain that already is a Server links to it and cannot be chosen again.
  await expect(machines.getByRole('link', { name: 'Already gpu-node-03' })).toBeVisible()
  await expect(machines.getByRole('checkbox', { name: 'lab-vm-3' })).toBeDisabled()

  await machines.getByText('lab-vm-1', { exact: true }).click()
  await machines.getByText('lab-vm-2', { exact: true }).click()
  await dialog.getByRole('combobox', { name: 'Boot ISO' }).click()
  await dialog.getByRole('option', { name: /taipei-rack/ }).click()
  await dialog.getByText('Stop a running virtual machine').click()
  await dialog.getByRole('button', { name: 'Enroll 2 virtual machines' }).click()

  await expect(dialog.getByText('Enrolling 2 virtual machines')).toBeVisible()
  expect(requests).toEqual([{
    integrationId: 'maas-a', hypervisorServerId: 'srv-1', domains: ['lab-vm-1', 'lab-vm-2'], bootIsoId: 'iso-taipei', powerOffRunning: true,
  }])
  await dialog.getByRole('link', { name: 'View workflow' }).click()
  await expect(page).toHaveURL(/\/workflows\/op-vm-enroll/)
})

test('a Site without a provisioner is sent to connect one', async ({ page }) => {
  await installApiFixtures(page, { fleetSize: 0, noProvisioners: true })
  await page.goto('/servers?site=site-a')

  await expect(page.getByText('No provisioner connected')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Add servers' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Connect a provisioner' }).click()
  await expect(page).toHaveURL(/\/infrastructure\/integrations\?site=site-a/)
})

test('a user who is not an admin and sees no Servers is not sent to connect a provisioner', async ({ page }) => {
  const integrationReads: string[] = []
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/v1/integrations') integrationReads.push(request.url())
  })
  await installApiFixtures(page, { fleetSize: 0, noProvisioners: true, identity: 'member' })
  await page.goto('/servers?site=site-a')

  await expect(page.getByText('No servers available')).toBeVisible()
  await expect(page.getByText('An admin can add Servers to your Pool.')).toBeVisible()
  await expect(page.getByText('No provisioner connected')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Connect a provisioner' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Add servers' })).toHaveCount(0)
  expect(integrationReads).toEqual([])
})

test('hardware inspection waiting for attention points to Boot Media and the Workflow', async ({ page }) => {
  await installApiFixtures(page, { inspectionAttentionServerIds: ['srv-2'] })
  await page.goto('/servers?site=site-a')

  await expect(page.getByText('Hardware inspection needs attention')).toBeVisible()
  await expect(page.getByText("If the server can't PXE boot, enable its Boot Media, then retry.")).toBeVisible()
  await page.getByRole('button', { name: 'View workflow' }).click()
  await expect(page).toHaveURL(/\/workflows\/op-inspect-srv-2/)
})
