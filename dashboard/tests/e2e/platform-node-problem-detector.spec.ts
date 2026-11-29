import { expect, test, type Page } from 'playwright/test'
import { expectPlatformInstallStarted, installApiFixtures } from './fixtures'

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('swallow.appearance', 'light')
    localStorage.setItem('access_token', 'e2e-token')
  })
})

async function chooseOption(page: Page, fieldLabel: string, optionLabel: string) {
  await page.getByRole('combobox', { name: fieldLabel, exact: true }).click()
  await page.getByRole('option', { name: optionLabel, exact: true }).click()
}

/** Reads a Review card of the deploy wizard as label → value pairs. */
async function reviewCard(page: Page, title: string): Promise<Record<string, string>> {
  const card = page.locator('.sw-platform-review-card').filter({ has: page.getByRole('heading', { name: title, exact: true }) })
  const labels = await card.getByRole('term').allInnerTexts()
  const values = await card.getByRole('definition').allInnerTexts()
  return Object.fromEntries(labels.map((label, index) => [label, values[index]]))
}

// platforms.md "Node Problem Detector": a Kubernetes deploy may run the detector on every node, GPU
// or not. It is off unless the user turns it on, and the request carries the setting either way.
for (const include of [true, false]) {
  test(`the Kubernetes wizard offers the Node Problem Detector and submits it ${include ? 'on' : 'off'}`, async ({ page }) => {
    let deployBody: Record<string, unknown> | undefined
    await installApiFixtures(page, { freePlatformCandidates: true, onPlatformDeploymentRequest: (body) => { deployBody = body } })
    await page.goto('/platforms/deploy/kubernetes?site=site-a')
    await page.getByLabel('Platform name').fill('edge-k0s')
    await page.getByRole('button', { name: 'Next' }).click()
    await page.getByRole('radio', { name: /Standalone/ }).locator('xpath=following-sibling::*[1]').click()
    await chooseOption(page, 'Role for gpu-node-04', 'Standalone node')
    await page.getByRole('button', { name: 'Next' }).click()

    const detector = page.getByRole('switch', { name: 'Enable Node Problem Detector' })
    await expect(detector).not.toBeChecked()
    await expect(page.getByText(/reports kernel and filesystem problems/)).toBeVisible()
    if (include) {
      await detector.locator('xpath=following-sibling::*[1]').click()
      await expect(detector).toBeChecked()
      await expect(page.getByText(/Turning it off after deployment goes through a Change Plan/)).toBeVisible()
    }

    await page.getByRole('button', { name: 'Next' }).click()
    await page.getByRole('button', { name: 'Next' }).click()
    await expect(page.getByRole('heading', { name: 'Review deployment' })).toBeVisible()
    expect((await reviewCard(page, 'Monitoring'))['Node Problem Detector']).toBe(include ? 'On every node' : 'Not included')
    await page.getByRole('button', { name: 'Deploy Kubernetes Platform' }).click()
    await expectPlatformInstallStarted(page)
    expect(deployBody?.nodeProblemDetector).toEqual({ enabled: include })
  })
}

// Turning the detector on for a deployed Platform is non-destructive: the confirmation names what
// happens, the write keeps the rest of the spec, and the section shows the redeploy running.
test('a deployed Kubernetes Platform turns the Node Problem Detector on from Configuration', async ({ page }) => {
  const writes: Array<{ settings: Record<string, unknown>; approved: boolean }> = []
  await installApiFixtures(page, { onNodeProblemDetectorRequest: (_platformId, settings, approved) => { writes.push({ settings, approved }) } })
  await page.goto('/platforms/platform-a/configuration?site=site-a')

  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  const toggle = section.getByRole('switch', { name: 'Run the Node Problem Detector' })
  await expect(toggle).not.toBeChecked()
  await expect(section).toContainText('Off')
  await expect(section).toContainText('Not installed.')

  await toggle.locator('..').click()
  const dialog = page.getByRole('alertdialog', { name: 'Turn on the Node Problem Detector' })
  await expect(dialog).toContainText('Swallow deploys production-k0s again to install the Node Problem Detector on every node.')
  await dialog.getByRole('button', { name: 'Turn on' }).click()

  await expect(dialog).toHaveCount(0)
  expect(writes).toHaveLength(1)
  expect(writes[0].settings.nodeProblemDetector).toEqual({ enabled: true })
  expect(writes[0].settings.k0sVersion).toBe('v1.36.3+k0s.2')
  await expect(page.getByText('Turning on the Node Problem Detector')).toBeVisible()
  await expect(section).toContainText('Turning on')
  await expect(toggle).toBeChecked()
  await expect(toggle).toBeDisabled()
  await expect(section).toContainText('Wait for the running change to finish.')
})

// With the GPU Operator's exporter on, the detector brings Auto Node Remediation with it either way,
// so the confirmation says so; the write is the same and carries the approval.
test('the Node Problem Detector switch names the Auto Node Remediation that comes and goes with it', async ({ page }) => {
  const writes: Array<{ settings: Record<string, unknown>; approved: boolean }> = []
  await installApiFixtures(page, {
    platformGPUOperatorSettings: { metricsExporter: true },
    onNodeProblemDetectorRequest: (_platformId, settings, approved) => { writes.push({ settings, approved }) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')

  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  await section.getByRole('switch', { name: 'Run the Node Problem Detector' }).locator('..').click()
  const dialog = page.getByRole('alertdialog', { name: 'Turn on the Node Problem Detector' })
  await expect(dialog).toContainText('this also turns on Auto Node Remediation')
  await expect(dialog).toContainText('reboots it unless it runs from RAM')
  await dialog.getByRole('button', { name: 'Turn on' }).click()

  await expect(dialog).toHaveCount(0)
  expect(writes).toEqual([expect.objectContaining({ approved: true })])
  expect(writes[0].settings.nodeProblemDetector).toEqual({ enabled: true })
  expect(writes[0].settings.gpuOperator).not.toHaveProperty('autoNodeRemediation')
})

for (const remediationOff of [false, true]) {
  test(`turning the detector off ${remediationOff ? 'says nothing of' : 'says it stops'} Auto Node Remediation ${remediationOff ? 'the spec turned off' : 'that runs with it'}`, async ({ page }) => {
    await installApiFixtures(page, {
      nodeProblemDetectorPlatforms: ['platform-a'],
      platformGPUOperatorSettings: { metricsExporter: true, ...(remediationOff ? { autoNodeRemediation: false } : {}) },
    })
    await page.goto('/platforms/platform-a/configuration?site=site-a')
    const section = page.getByRole('region', { name: 'Node Problem Detector' })
    await section.getByRole('switch', { name: 'Run the Node Problem Detector' }).locator('..').click()
    const dialog = page.getByRole('alertdialog', { name: 'Turn off the Node Problem Detector' })
    await expect(dialog).toContainText('Whatever acts on node conditions then no longer sees node problems.')
    if (remediationOff) await expect(dialog).not.toContainText('Auto Node Remediation')
    else await expect(dialog).toContainText('Auto Node Remediation stops with it')
  })
}

// Turning it off is destructive: the confirmation names the consequence and is the approval, so the
// write carries approve=true and the redeploy starts at once.
test('turning the Node Problem Detector off asks first and approves its Change Plan with the write', async ({ page }) => {
  const writes: Array<{ settings: Record<string, unknown>; approved: boolean }> = []
  await installApiFixtures(page, {
    nodeProblemDetectorPlatforms: ['platform-a'],
    onNodeProblemDetectorRequest: (_platformId, settings, approved) => { writes.push({ settings, approved }) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')

  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  const toggle = section.getByRole('switch', { name: 'Run the Node Problem Detector' })
  await expect(toggle).toBeChecked()
  await expect(section).toContainText('Installed on every node of the cluster.')

  await toggle.locator('..').click()
  const dialog = page.getByRole('alertdialog', { name: 'Turn off the Node Problem Detector' })
  await expect(dialog).toContainText('Whatever acts on node conditions then no longer sees node problems.')
  await expect(dialog).toContainText('Once the change starts it cannot be undone')
  await dialog.getByRole('button', { name: 'Turn off' }).click()

  await expect(dialog).toHaveCount(0)
  expect(writes).toEqual([expect.objectContaining({ approved: true })])
  expect(writes[0].settings.nodeProblemDetector).toEqual({ enabled: false })
  await expect(page).toHaveURL('/platforms/platform-a/configuration?site=site-a')
  await expect(page.getByText('Turning off the Node Problem Detector')).toBeVisible()
  await expect(section).toContainText('Turning off')
})

// With the Change Plan policy's safety switch on, the confirmed change still waits: the user is told
// why and taken to Change Plans, and the section says the spec is not applied yet.
test('a Node Problem Detector removal that waits for approval goes to Change Plans', async ({ page }) => {
  await installApiFixtures(page, { nodeProblemDetectorPlatforms: ['platform-a'], requireSeparateApproval: true })
  await page.goto('/platforms/platform-a/configuration?site=site-a')

  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  await section.getByRole('switch', { name: 'Run the Node Problem Detector' }).locator('..').click()
  await page.getByRole('alertdialog', { name: 'Turn off the Node Problem Detector' }).getByRole('button', { name: 'Turn off' }).click()

  await expect(page.getByText('The Node Problem Detector change waits for approval')).toBeVisible()
  await expect(page).toHaveURL(/\/change-plans\?site=site-a$/)
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  await expect(section).toContainText('Not applied')
  await expect(section).toContainText('The spec turns it off, but the cluster still runs it.')
})

const NIC_RULE = {
  name: 'nic-link', kind: 'custom-plugin', target: 'all',
  config: {
    plugin: 'custom', source: 'nic-link-monitor',
    conditions: [{ type: 'NicLinkDown', reason: 'NicLinkUp', message: 'The NIC link is up' }],
    rules: [{ type: 'permanent', condition: 'NicLinkDown', reason: 'NicLinkDown', path: '/custom-config/check-nic.sh' }],
  },
  scripts: [{ name: 'check-nic.sh', content: '#!/bin/sh\nexit 0\n' }],
}
const DISK_RULE = {
  name: 'disk-io', kind: 'system-log',
  config: {
    plugin: 'kmsg', logPath: '/dev/kmsg', lookback: '5m', bufferSize: 10, source: 'disk-io-monitor',
    conditions: [{ type: 'DiskIOError', reason: 'NoDiskIOError', message: 'No disk I/O errors' }],
    rules: [{ type: 'permanent', condition: 'DiskIOError', reason: 'DiskIOError', pattern: 'I/O error.*' }],
  },
}

// platforms.md "Custom Monitors": a rule added while the detector runs redeploys it without a Change
// Plan; the write keeps the detector on and carries the starter script the user kept.
test('a custom rule added while the detector runs redeploys it with the rule', async ({ page }) => {
  const writes: Array<{ customMonitors: unknown; approved: boolean }> = []
  await installApiFixtures(page, {
    nodeProblemDetectorPlatforms: ['platform-a'],
    onNodeProblemDetectorRulesRequest: (_platformId, customMonitors, approved) => { writes.push({ customMonitors, approved }) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  await expect(section.getByText('No custom rules. The detector runs only its built-in checks.')).toBeVisible()

  await section.getByRole('button', { name: 'Add rule' }).click()
  const dialog = page.getByRole('dialog', { name: 'Add a custom rule' })
  await expect(dialog.getByText('Scripts run as root on the nodes')).toBeVisible()
  await expect(dialog.getByText(/Saving deploys the detector again with this rule/)).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Add rule' })).toBeDisabled()
  await dialog.getByLabel(/^Name/).fill('nic-link')
  await expect(dialog.getByText(/It sets the node conditions NicLinkDown\./)).toBeVisible()
  await dialog.getByRole('button', { name: 'Add rule' }).click()

  await expect(dialog).toHaveCount(0)
  expect(writes).toHaveLength(1)
  expect(writes[0].approved).toBe(true)
  expect(writes[0].customMonitors).toEqual([expect.objectContaining({
    name: 'nic-link', kind: 'custom-plugin', target: 'all',
    config: expect.objectContaining({ plugin: 'custom', source: 'nic-link-monitor' }),
    scripts: [expect.objectContaining({ name: 'check-nic-link.sh', content: expect.stringMatching(/^#!\/bin\/sh\n/) })],
  })])
  await expect(page.getByText('Custom rule nic-link added')).toBeVisible()
  const rules = section.getByRole('table', { name: 'Custom rules' })
  await expect(rules.getByRole('row', { name: /nic-link/ })).toContainText('Script')
  await expect(rules.getByRole('row', { name: /nic-link/ })).toContainText('NicLinkDown')
  await expect(section).toContainText('Wait for the running change to finish.')
  await expect(section.getByRole('button', { name: 'Add rule' })).toHaveCount(0)
})

// Changing and removing rewrite the whole list in spec order; with the detector off, only the spec
// changes, which both dialogs say.
test('custom rules are changed and removed in place while the detector is off', async ({ page }) => {
  const writes: unknown[] = []
  await installApiFixtures(page, {
    nodeProblemDetectorCustomMonitors: { 'platform-a': [NIC_RULE, DISK_RULE] },
    onNodeProblemDetectorRulesRequest: (_platformId, customMonitors) => { writes.push(customMonitors) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  const rules = section.getByRole('table', { name: 'Custom rules' })
  await expect(rules.getByRole('row', { name: /disk-io/ })).toContainText('Log pattern')
  await expect(rules.getByRole('row', { name: /disk-io/ })).toContainText('Every node')

  await section.getByRole('button', { name: 'Change custom rule disk-io' }).click()
  const dialog = page.getByRole('dialog', { name: 'Change custom rule disk-io' })
  await expect(dialog.getByText(/The detector is off, so the rule is only kept in the spec/)).toBeVisible()
  await page.getByRole('combobox', { name: 'Runs on', exact: true }).click()
  await page.getByRole('option', { name: 'GPU nodes', exact: true }).click()
  await dialog.getByRole('button', { name: 'Save rule' }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes).toEqual([[NIC_RULE, { ...DISK_RULE, target: 'gpu' }]])
  await expect(rules.getByRole('row', { name: /disk-io/ })).toContainText('GPU nodes')

  await section.getByRole('button', { name: 'Remove custom rule nic-link' }).click()
  const confirm = page.getByRole('alertdialog', { name: 'Remove custom rule nic-link' })
  await expect(confirm).toContainText('the detector is off, so nothing changes on the nodes')
  await confirm.getByRole('button', { name: 'Remove' }).click()
  await expect(confirm).toHaveCount(0)
  expect(writes[1]).toEqual([{ ...DISK_RULE, target: 'gpu' }])
  await expect(page.getByText('Custom rule nic-link removed')).toBeVisible()
  await expect(rules.getByRole('row', { name: /nic-link/ })).toHaveCount(0)
})

// The dialog's own checks spare a round trip; a refusal only the API knows (a reserved condition
// type) stays in the dialog with the form intact.
test('the custom rule dialog checks the configuration and shows the API refusal', async ({ page }) => {
  await installApiFixtures(page, {
    nodeProblemDetectorPlatforms: ['platform-a'],
    nodeProblemDetectorRulesRefusal: 'nodeProblemDetector.customMonitors[0].config.conditions[0].type "KernelDeadlock" is a condition type the detector\'s built-in monitors set',
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  await section.getByRole('button', { name: 'Add rule' }).click()
  const dialog = page.getByRole('dialog', { name: 'Add a custom rule' })
  await dialog.getByLabel(/^Name/).fill('Bad_Name')
  await expect(dialog.getByText(/Name the rule with lowercase letters/)).toBeVisible()
  await dialog.getByLabel(/^Name/).fill('kernel')
  const config = dialog.getByLabel('Configuration (JSON)')
  await config.fill('{ "plugin": "custom", ')
  await expect(dialog.getByText(/The configuration is not valid JSON/)).toBeVisible()
  await config.fill(JSON.stringify({ plugin: 'kmsg', source: 'kernel' }))
  await expect(dialog.getByText(/configuration sets "plugin" to "custom"/)).toBeVisible()
  await config.fill(JSON.stringify({ plugin: 'custom', source: 'kernel', conditions: [{ type: 'KernelDeadlock' }] }))
  await dialog.getByLabel('Content').fill('exit 0')
  await expect(dialog.getByText(/must start with an interpreter line/)).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Add rule' })).toBeDisabled()
  await dialog.getByLabel('Content').fill('#!/bin/sh\nexit 0\n')
  await dialog.getByRole('button', { name: 'Add rule' }).click()

  await expect(dialog.getByText('The rule was not saved')).toBeVisible()
  await expect(dialog).toContainText('is a condition type the detector\'s built-in monitors set')
  await expect(dialog).toContainText('req-npd-rules-refused')
  await expect(dialog.getByLabel(/^Name/)).toHaveValue('kernel')
})

// Turning the detector off writes only `enabled`, so its rules stay in the spec for later.
test('turning the Node Problem Detector off keeps its custom rules', async ({ page }) => {
  const writes: Array<Record<string, unknown>> = []
  await installApiFixtures(page, {
    nodeProblemDetectorPlatforms: ['platform-a'],
    nodeProblemDetectorCustomMonitors: { 'platform-a': [NIC_RULE] },
    onNodeProblemDetectorRequest: (_platformId, settings) => { writes.push(settings) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  await section.getByRole('switch', { name: 'Run the Node Problem Detector' }).locator('..').click()
  await page.getByRole('alertdialog', { name: 'Turn off the Node Problem Detector' }).getByRole('button', { name: 'Turn off' }).click()
  await expect(page.getByText('Turning off the Node Problem Detector')).toBeVisible()
  expect(writes.map((settings) => settings.nodeProblemDetector)).toEqual([{ enabled: false, customMonitors: [NIC_RULE] }])
})

// servers-list.md `membership.conditions`: the Cluster tab shows on each node the conditions membership
// sync recorded on its Server, and Details lists them.
test('the Cluster tab shows each node\'s conditions and lists them on request', async ({ page }) => {
  await installApiFixtures(page)
  await page.goto('/platforms/platform-a/cluster?site=site-a')
  const nodes = page.getByRole('table', { name: 'Kubernetes nodes' })
  const row = (node: string) => nodes.getByRole('row').filter({ hasText: node })
  await expect(row('gpu-node-01')).toContainText('No problems')
  await expect(row('gpu-node-02')).toContainText('1 problem')
  await expect(row('gpu-node-02')).toContainText('AMDGPUUnhealthy')
  await expect(row('gpu-node-03')).toContainText('None reported')
  await expect(row('gpu-node-03').getByRole('button', { name: 'Show the conditions of gpu-node-03' })).toHaveCount(0)

  await row('gpu-node-02').getByRole('button', { name: 'Show the conditions of gpu-node-02' }).click()
  const dialog = page.getByRole('dialog', { name: 'Conditions of gpu-node-02' })
  await expect(dialog).toContainText('GPU 3 reports uncorrectable ECC errors')
  await expect(dialog.getByText('FrequentKubeletRestart', { exact: true })).toBeVisible()
  await expect(dialog.getByText('KernelDeadlock', { exact: true })).toBeVisible()
  await expect(dialog.getByText('Not reported')).toHaveCount(3)
  await dialog.getByRole('button', { name: 'Close' }).click()
  await expect(dialog).toHaveCount(0)
})

// Pool members read the rules, scripts included in the spec, but only those who may change the
// Platform get the actions.
test('a member of the Pool reads the custom rules without their actions', async ({ page }) => {
  await installApiFixtures(page, { identity: 'member', nodeProblemDetectorCustomMonitors: { 'platform-a': [NIC_RULE] } })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'Node Problem Detector' })
  await expect(section.getByRole('table', { name: 'Custom rules' }).getByRole('row', { name: /nic-link/ })).toContainText('check-nic.sh')
  await expect(section.getByRole('button', { name: 'Add rule' })).toHaveCount(0)
  await expect(section.getByRole('button', { name: 'Change custom rule nic-link' })).toHaveCount(0)
  await expect(section.getByText('Only an owner of the Platform’s Pool or an admin can change this.')).toBeVisible()
})
