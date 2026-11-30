import { expect, test, type Page } from 'playwright/test'
import { installApiFixtures, expectPlatformInstallStarted } from './fixtures'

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

/** Fills Basics and assigns gpu-node-01 as control plane with the given workers. */
async function startKubernetesDeploy(page: Page, workers: string[]) {
  await page.goto('/platforms/deploy/kubernetes?site=site-a')
  await page.getByLabel('Platform name').fill('gpu-k0s')
  await page.getByRole('button', { name: 'Next' }).click()
  await page.getByRole('radio', { name: /Multi-node \(non-HA\)/ }).locator('xpath=following-sibling::*[1]').click()
  await chooseOption(page, 'Role for gpu-node-01', 'Control-plane')
  for (const worker of workers) await chooseOption(page, `Role for ${worker}`, 'Worker')
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByRole('heading', { name: 'Kubernetes features' })).toBeVisible()
}

/** Returns from the Features step to the Topology step, gives the listed Servers a role, and comes back. */
async function changeRoles(page: Page, roles: Record<string, 'Worker' | 'Not included'>) {
  await page.getByRole('button', { name: 'Back' }).click()
  await expect(page.getByRole('heading', { name: 'Topology and machines' })).toBeVisible()
  for (const [server, role] of Object.entries(roles)) await chooseOption(page, `Role for ${server}`, role)
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByRole('heading', { name: 'Kubernetes features' })).toBeVisible()
}

/** Goes from the Features step to Review and reads its Features card as label → value pairs. */
async function reviewFeatures(page: Page): Promise<Record<string, string>> {
  await page.getByRole('button', { name: 'Next' }).click()
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByRole('heading', { name: 'Review deployment' })).toBeVisible()
  const card = page.locator('.sw-platform-review-card').filter({ has: page.getByRole('heading', { name: 'Features', exact: true }) })
  const labels = await card.getByRole('term').allInnerTexts()
  const values = await card.getByRole('definition').allInnerTexts()
  return Object.fromEntries(labels.map((label, index) => [label, values[index]]))
}

const CLOCK_CHECK_REVIEW = { 'Clock check': 'Required: an unsynchronized node fails the deployment' }

// The GPU Operator is a deploy feature (decision 062) the wizard proposes, with its Device Metrics
// Exporter as the Platform's GPU monitoring (monitoring.md §4.2), whenever a selected workload
// Server has an AMD compute GPU. The other defaults follow the contract, the request derives
// gpuStackOwner server-side, and no node is listed or chosen because the operator's Node Feature
// Discovery decides.
test('the deploy wizard proposes the AMD GPU Operator with GPU monitoring for AMD workload Servers', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await installApiFixtures(page, { freePlatformCandidates: true, onPlatformDeploymentRequest: (body) => { submitted = body } })
  await startKubernetesDeploy(page, ['gpu-node-02', 'gpu-node-03'])

  await expect(page.getByRole('switch', { name: 'Enable AMD GPU Operator' })).toBeChecked()
  await expect(page.getByRole('combobox', { name: 'GPU Operator version' })).toContainText('v1.5.1 (verified default)')
  await expect(page.getByRole('combobox', { name: 'GPU allocation mode' })).toContainText('Device Plugin')
  await expect(page.getByRole('combobox', { name: 'DRA driver version' })).toHaveCount(0)
  await expect(page.getByRole('switch', { name: 'Node Labeller' })).toBeChecked()
  await expect(page.getByRole('switch', { name: 'Device Metrics Exporter' })).toBeChecked()

  await expect(page.getByRole('group', { name: 'Managed GPU nodes' })).toHaveCount(0)
  await expect(page.getByRole('checkbox', { name: 'gpu-node-02' })).toHaveCount(0)
  await expect(page.getByText(/manages every node its Node Feature Discovery finds/)).toBeVisible()

  await chooseOption(page, 'GPU allocation mode', 'DRA')
  await expect(page.getByRole('combobox', { name: 'DRA driver version' })).toContainText('v1.0.1')
  await expect(page.getByRole('combobox', { name: 'GPU resource naming' })).toHaveCount(0)

  expect(await reviewFeatures(page)).toEqual({
    'AMD GPU Operator': 'v1.5.1 · DRA',
    'DRA driver': 'v1.0.1',
    'Node Labeller': 'On',
    'GPU monitoring': 'Device Metrics Exporter, collected by the Site Prometheus',
    'Auto Node Remediation': 'On while the Node Problem Detector runs',
    ...CLOCK_CHECK_REVIEW,
  })
  await page.getByRole('button', { name: 'Deploy Kubernetes Platform' }).click()

  await expectPlatformInstallStarted(page)
  expect(submitted?.gpuStackOwner).toBeUndefined()
  expect(submitted?.gpuOperator).toEqual({
    enabled: true, allocationMode: 'dra', resourceNaming: 'single',
    nodeLabeller: true, metricsExporter: true,
  })
  await page.getByRole('tablist', { name: 'Platform workspace' }).getByRole('tab', { name: 'Configuration' }).click()
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByText('Installing', { exact: true })).toBeVisible()
})

// A pointer user must be able to turn the proposed exporter off; the labeller's switch shares the
// same markup. The review then says what the deploy leaves out.
test('a click turns off the GPU Operator metrics exporter and its node labeller', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await installApiFixtures(page, { freePlatformCandidates: true, onPlatformDeploymentRequest: (body) => { submitted = body } })
  await startKubernetesDeploy(page, ['gpu-node-02', 'gpu-node-03'])

  const exporter = page.getByRole('switch', { name: 'Device Metrics Exporter' })
  const labeller = page.getByRole('switch', { name: 'Node Labeller' })
  await exporter.locator('xpath=following-sibling::*[1]').click()
  await labeller.locator('xpath=following-sibling::*[1]').click()
  await expect(exporter).not.toBeChecked()
  await expect(labeller).not.toBeChecked()

  expect(await reviewFeatures(page)).toEqual({
    'AMD GPU Operator': 'v1.5.1 · Device Plugin',
    'Resource naming': 'Single (amd.com/gpu)',
    'Node Labeller': 'Off',
    'GPU monitoring': 'Off',
    ...CLOCK_CHECK_REVIEW,
  })
  await page.getByRole('button', { name: 'Deploy Kubernetes Platform' }).click()
  await expectPlatformInstallStarted(page)
  expect(submitted?.gpuOperator).toEqual({
    enabled: true, allocationMode: 'device-plugin', resourceNaming: 'single',
    nodeLabeller: false, metricsExporter: false,
  })
})

// Auto Node Remediation comes with the exporter it needs and is left to the API's default, which
// turns it on only where it applies; turning it off is the one value the wizard sends. The text
// says what the operator then does on its own, and why the switch cannot know about SR-IOV nodes.
test('Auto Node Remediation is proposed with the exporter and is sent only when turned off', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await installApiFixtures(page, { freePlatformCandidates: true, onPlatformDeploymentRequest: (body) => { submitted = body } })
  await startKubernetesDeploy(page, ['gpu-node-02', 'gpu-node-03'])

  const remediation = page.getByRole('switch', { name: 'Auto Node Remediation' })
  await expect(remediation).toBeChecked()
  await expect(page.getByText(/outside Swallow's workflows\. It stays off when a node uses an SR-IOV virtual function\. On a Platform that runs from RAM the reboot is skipped\./)).toBeVisible()
  const exporter = page.getByRole('switch', { name: 'Device Metrics Exporter' })
  await exporter.locator('xpath=following-sibling::*[1]').click()
  await expect(remediation).toHaveCount(0)
  await exporter.locator('xpath=following-sibling::*[1]').click()
  await remediation.locator('xpath=following-sibling::*[1]').click()
  await expect(remediation).not.toBeChecked()

  expect(await reviewFeatures(page)).toMatchObject({ 'Auto Node Remediation': 'Off' })
  await page.getByRole('button', { name: 'Deploy Kubernetes Platform' }).click()
  await expectPlatformInstallStarted(page)
  expect(submitted?.gpuOperator).toEqual({
    enabled: true, allocationMode: 'device-plugin', resourceNaming: 'single',
    nodeLabeller: true, metricsExporter: true, autoNodeRemediation: false,
  })
})

// The record carries only a run's Auto Node Remediation outcome, not the setting, so the section and
// the dialog read the setting from the desired spec; on RAM-deployed members both say the reboot is skipped. Turning it back on drops the
// field rather than sending true, which the API refuses without the Node Problem Detector.
test('a Platform shows Auto Node Remediation from its spec and turns it back on by omitting it', async ({ page }) => {
  const requests: Array<Record<string, unknown>> = []
  await installApiFixtures(page, {
    platformGPUOperatorSettings: { metricsExporter: true, autoNodeRemediation: false },
    ephemeralServerIds: ['srv-1', 'srv-2', 'srv-3'],
    onGPUOperatorRequest: (_, body) => { requests.push(body) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByRole('definition').filter({ hasText: /^Off$/ })).toHaveCount(1)
  await expect(section.getByRole('term').filter({ hasText: 'Auto Node Remediation' })).toBeVisible()

  await section.getByRole('button', { name: 'Configure' }).click()
  const dialog = page.getByRole('dialog', { name: 'Configure AMD GPU Operator' })
  const remediation = dialog.getByRole('switch', { name: 'Auto Node Remediation' })
  await expect(remediation).not.toBeChecked()
  await expect(dialog.getByText(/This Platform runs from RAM, so the reboot is skipped\./)).toBeVisible()
  await remediation.locator('xpath=following-sibling::*[1]').click()
  await expect(remediation).toBeChecked()
  await dialog.getByRole('button', { name: 'Apply changes' }).click()

  await expect(dialog).toBeHidden()
  expect(requests).toEqual([{
    enabled: true, version: 'v1.5.1', allocationMode: 'device-plugin', resourceNaming: 'single',
    nodeLabeller: true, metricsExporter: true,
  }])
  await expect(section.getByRole('definition').filter({ hasText: 'On while the Node Problem Detector runs, without the reboot step' })).toBeVisible()
})

// platforms.md "Auto Node Remediation": only the run finds the nodes that use an SR-IOV virtual
// function, so the section reads that from the record's last outcome, not from the spec.
test('the GPU Operator section names the Servers whose virtual functions left Auto Node Remediation off', async ({ page }) => {
  await installApiFixtures(page, {
    platformGPUOperatorSettings: { metricsExporter: true, autoNodeRemediationOutcome: { active: false, virtualFunctionServerIds: ['srv-2', 'srv-3'] } },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByRole('definition').filter({ hasText: 'Off: gpu-node-02, gpu-node-03 use SR-IOV virtual functions' })).toBeVisible()
  await expect(section).not.toContainText('On while the Node Problem Detector runs')
})

test('the GPU Operator is not proposed and cannot be chosen without an AMD workload node', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await installApiFixtures(page, { freePlatformCandidates: true, onPlatformDeploymentRequest: (body) => { submitted = body } })
  await startKubernetesDeploy(page, ['gpu-node-04'])

  const install = page.getByRole('switch', { name: 'Enable AMD GPU Operator' })
  await expect(install).not.toBeChecked()
  await expect(install).toBeDisabled()
  await expect(page.getByText('None of the selected workload Servers has an AMD compute GPU.')).toBeVisible()
  await expect(page.getByRole('combobox', { name: 'GPU allocation mode' })).toHaveCount(0)
  expect(await reviewFeatures(page)).toEqual({ 'AMD GPU Operator': 'Not installed', ...CLOCK_CHECK_REVIEW })
  await page.getByRole('button', { name: 'Deploy Kubernetes Platform' }).click()
  await expectPlatformInstallStarted(page)
  expect(submitted?.gpuOperator).toBeUndefined()
})

// Until the card is touched the proposal follows the workers both ways, so losing the AMD workers
// never leaves an operator the backend refuses.
test('the untouched GPU Operator proposal follows the workload Servers', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await installApiFixtures(page, { freePlatformCandidates: true, onPlatformDeploymentRequest: (body) => { submitted = body } })
  await startKubernetesDeploy(page, ['gpu-node-04'])
  const install = page.getByRole('switch', { name: 'Enable AMD GPU Operator' })
  await expect(install).not.toBeChecked()

  await changeRoles(page, { 'gpu-node-02': 'Worker' })
  await expect(install).toBeChecked()
  await expect(page.getByRole('switch', { name: 'Device Metrics Exporter' })).toBeChecked()

  await changeRoles(page, { 'gpu-node-02': 'Not included' })
  await expect(install).not.toBeChecked()
  await expect(page.getByRole('button', { name: 'Next' })).toBeEnabled()
  expect(await reviewFeatures(page)).toEqual({ 'AMD GPU Operator': 'Not installed', ...CLOCK_CHECK_REVIEW })
  await page.getByRole('button', { name: 'Deploy Kubernetes Platform' }).click()
  await expectPlatformInstallStarted(page)
  expect(submitted?.gpuOperator).toBeUndefined()
})

test('an explicit GPU Operator off survives changing the workload Servers', async ({ page }) => {
  let submitted: Record<string, unknown> | undefined
  await installApiFixtures(page, { freePlatformCandidates: true, onPlatformDeploymentRequest: (body) => { submitted = body } })
  await startKubernetesDeploy(page, ['gpu-node-02'])
  const install = page.getByRole('switch', { name: 'Enable AMD GPU Operator' })
  await expect(install).toBeChecked()
  await install.locator('xpath=following-sibling::*[1]').click()
  await expect(install).not.toBeChecked()

  await changeRoles(page, { 'gpu-node-02': 'Not included', 'gpu-node-03': 'Worker' })
  await expect(install).not.toBeChecked()
  await changeRoles(page, { 'gpu-node-02': 'Worker' })
  await expect(install).not.toBeChecked()

  expect(await reviewFeatures(page)).toEqual({ 'AMD GPU Operator': 'Not installed', ...CLOCK_CHECK_REVIEW })
  await page.getByRole('button', { name: 'Deploy Kubernetes Platform' }).click()
  await expectPlatformInstallStarted(page)
  expect(submitted?.gpuOperator).toBeUndefined()
})

// Changing an option is a choice too: the operator stays on when its AMD workers go, and the step
// says why it cannot continue instead of sending what the backend refuses.
test('a touched GPU Operator stays on without AMD workers and blocks the Features step', async ({ page }) => {
  await installApiFixtures(page, { freePlatformCandidates: true })
  await startKubernetesDeploy(page, ['gpu-node-02'])
  const exporter = page.getByRole('switch', { name: 'Device Metrics Exporter' })
  await exporter.locator('xpath=following-sibling::*[1]').click()
  await expect(exporter).not.toBeChecked()

  await changeRoles(page, { 'gpu-node-02': 'Not included', 'gpu-node-04': 'Worker' })
  const install = page.getByRole('switch', { name: 'Enable AMD GPU Operator' })
  await expect(install).toBeChecked()
  await expect(exporter).not.toBeChecked()
  await expect(page.getByRole('button', { name: 'Next' })).toBeDisabled()
  await expect(page.getByRole('status').filter({ hasText: 'No workload Server in this Platform has an AMD compute GPU.' })).toBeVisible()

  await install.locator('xpath=following-sibling::*[1]').click()
  await expect(install).not.toBeChecked()
  await expect(page.getByRole('button', { name: 'Next' })).toBeEnabled()
})

test('a Platform shows its GPU Operator and starts changing the allocation mode once confirmed', async ({ page }) => {
  const requests: Array<Record<string, unknown>> = []
  await installApiFixtures(page, { onGPUOperatorRequest: (_, body) => { requests.push(body) } })
  await page.goto('/platforms/platform-a/configuration?site=site-a')

  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByText('Ready', { exact: true })).toBeVisible()
  await expect(section).toContainText('v1.5.1')
  await expect(section).toContainText('Device Plugin')
  await expect(section).not.toContainText('Managed nodes')

  await section.getByRole('button', { name: 'Configure' }).click()
  const dialog = page.getByRole('dialog', { name: 'Configure AMD GPU Operator' })
  await expect(dialog.getByRole('switch', { name: 'Enable AMD GPU Operator' })).toHaveCount(0)
  await dialog.getByRole('combobox', { name: 'GPU allocation mode', exact: true }).click()
  await page.getByRole('option', { name: 'DRA', exact: true }).click()
  await dialog.getByRole('button', { name: 'Apply changes' }).click()

  await expect(dialog).toBeHidden()
  expect(requests).toEqual([{
    enabled: true, version: 'v1.5.1', allocationMode: 'dra', resourceNaming: 'single',
    nodeLabeller: true, metricsExporter: false,
  }])
  // Changing a running operator is a Change Plan, which the confirmed dialog approved, so the
  // change starts here without a stop in Change Plans.
  await expect(page).toHaveURL('/platforms/platform-a/configuration?site=site-a')
  await expect(page.getByText('GPU Operator change started')).toBeVisible()
  await expect(section.getByText('Installing', { exact: true })).toBeVisible()
})

test('with the safety switch on, a confirmed GPU Operator change waits in Change Plans and says why', async ({ page }) => {
  await installApiFixtures(page, { requireSeparateApproval: true })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await section.getByRole('button', { name: 'Configure' }).click()
  const dialog = page.getByRole('dialog', { name: 'Configure AMD GPU Operator' })
  await dialog.getByRole('combobox', { name: 'GPU allocation mode', exact: true }).click()
  await page.getByRole('option', { name: 'DRA', exact: true }).click()
  await dialog.getByRole('button', { name: 'Apply changes' }).click()

  await expect(page).toHaveURL('/change-plans?site=site-a')
  await expect(page.getByText('GPU Operator change waits for approval')).toBeVisible()
  await expect(page.getByText('The Change Plan policy requires a separate approval. Approve it in Change Plans to apply it.')).toBeVisible()
  const plan = page.getByRole('article', { name: 'Change Plan for Platform production-k0s' }).first()
  await expect(plan).toContainText('change-gpu-operator')
  await expect(plan).toContainText('Why it waits: the Change Plan policy requires a separate approval.')
})

test('a refused GPU Operator change stays in the dialog with the reason', async ({ page }) => {
  await installApiFixtures(page, { gpuOperatorBusy: true })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await section.getByRole('button', { name: 'Configure' }).click()
  const dialog = page.getByRole('dialog', { name: 'Configure AMD GPU Operator' })
  await dialog.getByRole('button', { name: 'Apply changes' }).click()
  await expect(dialog).toContainText('targets are busy')
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(section.getByText('Ready', { exact: true })).toBeVisible()
})

test('uninstalling the GPU Operator asks first, then sends enabled false and starts', async ({ page }) => {
  const requests: Array<Record<string, unknown>> = []
  await installApiFixtures(page, { onGPUOperatorRequest: (_, body) => { requests.push(body) } })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await section.getByRole('button', { name: 'Uninstall' }).click()
  const confirm = page.getByRole('alertdialog', { name: 'Uninstall AMD GPU Operator' })
  await expect(confirm).toContainText('the Platform itself keeps running')
  await confirm.getByRole('button', { name: 'Uninstall GPU Operator' }).click()
  await expect.poll(() => requests).toEqual([{ enabled: false }])
  await expect(page).toHaveURL('/platforms/platform-a/configuration?site=site-a')
  await expect(page.getByText('GPU Operator uninstall started')).toBeVisible()
  await expect(section.getByText('Uninstalling', { exact: true })).toBeVisible()
})

test('a Platform without a GPU Operator offers to install it', async ({ page }) => {
  const requests: Array<Record<string, unknown>> = []
  await installApiFixtures(page, { withoutPlatformGPUOperator: true, onGPUOperatorRequest: (_, body) => { requests.push(body) } })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section).toContainText('Not installed. Install it to schedule workloads on the AMD GPUs of this Platform.')
  await section.getByRole('button', { name: 'Install' }).click()
  const dialog = page.getByRole('dialog', { name: 'Install AMD GPU Operator' })
  await expect(dialog.getByRole('group', { name: 'Managed GPU nodes' })).toHaveCount(0)
  // A new operator proposes the same defaults as the deploy wizard, GPU monitoring included.
  await expect(dialog.getByRole('switch', { name: 'Node Labeller' })).toBeChecked()
  await expect(dialog.getByRole('switch', { name: 'Device Metrics Exporter' })).toBeChecked()
  await dialog.getByRole('button', { name: 'Install GPU Operator' }).click()
  await expect(dialog).toBeHidden()
  // Turning the operator on converges without approval.
  await expect(section.getByText('Installing', { exact: true })).toBeVisible()
  expect(requests).toEqual([{
    enabled: true, allocationMode: 'device-plugin', resourceNaming: 'single',
    nodeLabeller: true, metricsExporter: true,
  }])
})

test('the Cluster tab shows the GPUs each node exposes', async ({ page }) => {
  await installApiFixtures(page)
  await page.goto('/platforms/platform-a?site=site-a')
  await page.getByRole('tablist', { name: 'Platform workspace' }).getByRole('tab', { name: 'Cluster' }).click()
  await expect(page).toHaveURL('/platforms/platform-a/cluster?site=site-a')
  const table = page.getByRole('table', { name: 'Kubernetes nodes' })
  await expect(table.getByRole('row', { name: /gpu-node-01/ })).toContainText('8 × amd.com/gpu')
  await expect(table.getByRole('row', { name: /gpu-node-02/ }).getByRole('cell').nth(5)).toHaveText('-')
})

const ECC_MAPPING = {
  nodeCondition: 'AMDGPUUncorrectableEccError', physicalActionNeeded: true,
  notifyRemediationMessage: 'Replace the GPU, then label the node to resume.',
  validationTestsProfile: { recipe: 'gst_stress', timeoutSeconds: 3600 },
}

// platforms.md "Remediation Mappings": while Auto Node Remediation runs (exporter and detector on),
// a mapping change is a destructive Change Plan that saving the dialog approves; only the fields that
// differ from the built-in values are written.
test('a remediation mapping added while Auto Node Remediation runs is approved with its Change Plan', async ({ page }) => {
  const writes: Array<{ mappings: unknown; approved: boolean }> = []
  await installApiFixtures(page, {
    platformGPUOperatorSettings: { metricsExporter: true },
    nodeProblemDetectorPlatforms: ['platform-a'],
    onRemediationMappingsRequest: (_platformId, mappings, approved) => { writes.push({ mappings, approved }) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByText(/Built-in mappings cover AMDGPUHardwareAssertionHwa, AMDGPUDeviceInternalError, AMDGPUUncorrectableEccError, AMDGPUKernelCrash/)).toBeVisible()
  await expect(section.getByText('No mappings of this Platform’s own. Only the built-in mappings apply.')).toBeVisible()

  await section.getByRole('button', { name: 'Add mapping' }).click()
  const dialog = page.getByRole('dialog', { name: 'Add a remediation mapping' })
  await expect(dialog.getByText(/saving is a Change Plan, and saving approves it/)).toBeVisible()
  await dialog.getByLabel(/^Node condition/).fill('NicLinkDown')
  await dialog.getByRole('switch', { name: 'Skip the reboot' }).locator('xpath=following-sibling::*[1]').click()
  await dialog.getByLabel('Notification message').fill('Check the cable of {nic}')
  await expect(dialog.getByText(/none of them a single quote, a brace, or a control character/)).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Add mapping' })).toBeDisabled()
  await dialog.getByLabel('Notification message').fill('Check the NIC cable.')
  await dialog.getByLabel('Window', { exact: true }).fill('2h')
  await dialog.getByRole('button', { name: 'Add mapping' }).click()

  await expect(dialog).toHaveCount(0)
  expect(writes).toEqual([{
    mappings: [{ nodeCondition: 'NicLinkDown', skipRebootStep: true, notifyRemediationMessage: 'Check the NIC cable.', recoveryPolicy: { windowSize: '2h' } }],
    approved: true,
  }])
  await expect(page.getByText('Remediation mapping of NicLinkDown added')).toBeVisible()
  const row = section.getByRole('table', { name: 'Remediation mappings' }).getByRole('row', { name: /NicLinkDown/ })
  await expect(row).toContainText('Skipped')
  await expect(row).toContainText('3 runs per 2h')
  await expect(row).toContainText('RVS gst_single ×1, 600 s')
  await expect(section.getByText('A GPU Operator change is running.')).toBeVisible()
})

// Mapping a built-in condition overrides it; removing that mapping returns it to the built-in one.
// With Auto Node Remediation turned off, both only change the spec.
test('remediation mappings are changed and removed while Auto Node Remediation is off', async ({ page }) => {
  const writes: unknown[] = []
  await installApiFixtures(page, {
    platformGPUOperatorSettings: { metricsExporter: true, autoNodeRemediation: false, remediationMappings: [ECC_MAPPING] },
    ephemeralServerIds: ['srv-1', 'srv-2', 'srv-3'],
    onRemediationMappingsRequest: (_platformId, mappings) => { writes.push(mappings) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByText(/Built-in mappings cover AMDGPUHardwareAssertionHwa, AMDGPUDeviceInternalError, AMDGPUKernelCrash:/)).toBeVisible()
  await expect(section.getByText(/Auto Node Remediation is off, so these take effect once it is turned on\./)).toBeVisible()
  const row = section.getByRole('table', { name: 'Remediation mappings' }).getByRole('row', { name: /AMDGPUUncorrectableEccError/ })
  await expect(row).toContainText('Skipped (nodes run from RAM)')
  await expect(row).toContainText('Waits for a person')
  await expect(row).toContainText('RVS gst_stress ×1, 3600 s')

  await section.getByRole('button', { name: 'Change the mapping of AMDGPUUncorrectableEccError' }).click()
  const dialog = page.getByRole('dialog', { name: 'Change the mapping of AMDGPUUncorrectableEccError' })
  await expect(dialog.getByLabel(/^Node condition/)).toBeDisabled()
  await expect(dialog.getByText(/nodes run from RAM, so the operator never reboots them/)).toBeVisible()
  await expect(dialog.getByText(/Auto Node Remediation is off, so the mapping is only kept/)).toBeVisible()
  await dialog.getByLabel('Iterations').fill('3')
  await dialog.getByRole('button', { name: 'Save mapping' }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes).toEqual([[{ ...ECC_MAPPING, validationTestsProfile: { recipe: 'gst_stress', iterations: 3, timeoutSeconds: 3600 } }]])
  await expect(page.getByText(/The mappings are kept in the spec and take effect once Auto Node Remediation runs\./)).toBeVisible()

  await section.getByRole('button', { name: 'Remove the mapping of AMDGPUUncorrectableEccError' }).click()
  const confirm = page.getByRole('alertdialog', { name: 'Remove the mapping of AMDGPUUncorrectableEccError' })
  await expect(confirm).toContainText('AMDGPUUncorrectableEccError goes back to its built-in mapping. Auto Node Remediation is off, so only the spec changes.')
  await confirm.getByRole('button', { name: 'Remove' }).click()
  await expect(confirm).toHaveCount(0)
  expect(writes[1]).toBeNull()
  await expect(section.getByText('No mappings of this Platform’s own. Only the built-in mappings apply.')).toBeVisible()
})

// Configure and Uninstall write the whole gpuOperator setting, so they carry the stored mappings.
test('configuring the GPU Operator keeps its remediation mappings', async ({ page }) => {
  const requests: Array<Record<string, unknown>> = []
  await installApiFixtures(page, {
    platformGPUOperatorSettings: { metricsExporter: true, remediationMappings: [ECC_MAPPING] },
    onGPUOperatorRequest: (_, body) => { requests.push(body) },
  })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await section.getByRole('button', { name: 'Configure' }).click()
  const dialog = page.getByRole('dialog', { name: 'Configure AMD GPU Operator' })
  await dialog.getByRole('switch', { name: 'Node Labeller' }).locator('xpath=following-sibling::*[1]').click()
  await dialog.getByRole('button', { name: 'Apply changes' }).click()
  await expect(dialog).toBeHidden()
  expect(requests).toEqual([expect.objectContaining({ nodeLabeller: false, remediationMappings: [ECC_MAPPING] })])
})

// A member of the Pool reads the mappings without the actions.
test('a member of the Pool reads the remediation mappings without their actions', async ({ page }) => {
  await installApiFixtures(page, { identity: 'member', platformGPUOperatorSettings: { metricsExporter: true, remediationMappings: [ECC_MAPPING] } })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByRole('table', { name: 'Remediation mappings' }).getByRole('row', { name: /AMDGPUUncorrectableEccError/ })).toBeVisible()
  await expect(section.getByRole('button', { name: 'Add mapping' })).toHaveCount(0)
  await expect(section.getByRole('button', { name: /Change the mapping of/ })).toHaveCount(0)
})

// Without the exporter there is no Auto Node Remediation, so the section lists no mappings.
test('the GPU Operator section lists no remediation mappings without the exporter', async ({ page }) => {
  await installApiFixtures(page, { platformGPUOperatorSettings: { metricsExporter: false } })
  await page.goto('/platforms/platform-a/configuration?site=site-a')
  const section = page.getByRole('region', { name: 'AMD GPU Operator' })
  await expect(section.getByRole('term').filter({ hasText: 'Device Metrics Exporter' })).toBeVisible()
  await expect(section.getByRole('heading', { name: 'Remediation mappings' })).toHaveCount(0)
})
