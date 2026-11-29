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
