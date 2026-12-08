import { expect, test, type Page } from 'playwright/test'
import { installApiFixtures } from './fixtures'

async function chooseSelectOption(page: Page, fieldLabel: string, optionLabel: string) {
  await page.getByRole('combobox', { name: fieldLabel, exact: true }).click()
  await page.getByRole('option', { name: optionLabel, exact: true }).click()
}

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    Date.now = () => Date.parse('2026-08-27T03:05:00Z')
    localStorage.setItem('swallow.appearance', 'light')
    localStorage.setItem('access_token', 'e2e-token')
    localStorage.removeItem('swallow.servers.group-by')
    localStorage.removeItem('swallow.servers.page-size')
  })
})

test('fleet overview, discovery search, quick lenses, and contextual actions stay independent', async ({ page }) => {
  await installApiFixtures(page, {
    readyServerCount: 1,
    existingServerIds: ['srv-4'],
    changingServerIds: ['srv-2'],
    ephemeralServerIds: ['srv-2'],
    lockedServerIds: ['srv-2'],
    failedServerIds: ['srv-3'],
    absentServerIds: ['srv-4'],
    serverHealth: { 'srv-3': 'unknown' },
    deploymentAttentionServerIds: ['srv-3'],
    multiGpuServerIds: ['srv-3'],
    extraTags: { 'srv-1': ['east', 'training'] },
  })
  await page.goto('/servers?site=site-a')

  const overview = page.locator('.sw-server-fleet-overview')
  await expect(overview.getByRole('heading', { name: '4 managed servers in scope' })).toBeVisible()
  await expect(overview.locator('[aria-label="Inventory"]')).toContainText('Total4')
  await expect(overview.locator('[aria-label="Inventory"]')).toContainText('Absent1')
  await expect(overview.locator('[aria-label="OS deployment"]')).toContainText('Verified0')
  await expect(overview.locator('[aria-label="OS deployment"]')).toContainText('Active1')
  await expect(overview.locator('[aria-label="OS deployment"]')).toContainText('Attention1')
  // Health counts every Server in scope: the ready, inspecting, and absent ones are N/A (swallow does
  // not monitor them), so the four add up to the total. Unknown is a warning, not a failure.
  for (const count of ['Up0', 'Down0', 'Unknown1', 'N/A3']) {
    await expect(overview.locator('[aria-label="Health"]')).toContainText(count)
  }
  await expect(overview).toHaveAttribute('data-tone', 'attention')
  await expect(page.getByText('Showing 1–3 of 3 servers')).toBeVisible()
  await expect(page.getByText('Live', { exact: true })).toBeVisible()

  const table = page.getByRole('table', { name: 'Servers' })
  const ready = table.getByRole('row').filter({ hasText: 'gpu-node-01' })
  const changing = table.getByRole('row').filter({ hasText: 'gpu-node-02' })
  await expect(table.getByText('Provider', { exact: true })).toHaveCount(0)
  const issue = table.getByRole('row').filter({ hasText: 'gpu-node-03' })
  const deployAction = ready.getByRole('button', { name: 'Deploy OS for gpu-node-01' })
  const workflowAction = changing.getByRole('link', { name: 'View workflow for gpu-node-02' })
  const reviewAction = issue.getByRole('link', { name: 'View workflow for gpu-node-03' })
  // Provider inspection is a generic in-progress state and outranks the swallow deploy result.
  await expect(changing.getByText('Inspecting', { exact: true })).toBeVisible()
  await expect(ready.getByText('Ready', { exact: true })).toBeVisible()
  // Its running time counts from when swallow first observed it (02:58:30 against a 03:05:00
  // page clock); an idle state has none.
  await expect(changing.getByText('Running for 6m 30s', { exact: true })).toBeVisible()
  await expect(ready.getByText(/^Running for/)).toHaveCount(0)
  await expect(workflowAction).toHaveAttribute('href', '/workflows/op-running?site=site-a')
  // A swallow deployment that needs review opens its Workflow, which holds the failed Step.
  await expect(reviewAction).toHaveAttribute('href', '/workflows/op-deploy-failed?site=site-a')
  // The contextual step is a frameless icon-and-text link on the Deployment line, after the state badge.
  const contextActions = [[deployAction, 'Deploy OS'], [workflowAction, 'View workflow'], [reviewAction, 'View workflow']] as const
  for (const [action, label] of contextActions) {
    await expect(action).toHaveText(label)
    const icon = action.locator('svg')
    await expect(icon).toHaveCount(1)
    await expect(action.locator('.sw-server-context-action__label')).toHaveCSS('text-decoration-line', 'underline')
    await expect(icon).toHaveCSS('text-decoration-line', 'none')
    await expect(action).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
    await expect(action).toHaveCSS('border-top-width', '0px')
    expect(await action.evaluate((link) => link.closest('td')?.classList.contains('sw-server-col--deployment'))).toBe(true)
    expect(await action.evaluate((link) => link.parentElement?.classList.contains('sw-deployment-summary__meta'))).toBe(true)
  }
  const deploymentActionPlacement = await deployAction.evaluate((link) => {
    const state = link.closest('.sw-deployment-summary')?.querySelector('.sw-deployment-summary__state')
    if (!(state instanceof HTMLElement)) throw new Error('Deployment state is missing')
    const stateBox = state.getBoundingClientRect()
    const actionBox = link.getBoundingClientRect()
    return {
      centerDelta: Math.abs((stateBox.top + stateBox.height / 2) - (actionBox.top + actionBox.height / 2)),
      actionAfterState: actionBox.left >= stateBox.right,
    }
  })
  expect(deploymentActionPlacement.centerDelta).toBeLessThanOrEqual(2)
  expect(deploymentActionPlacement.actionAfterState).toBe(true)
  await deployAction.focus()
  await expect(deployAction).toBeFocused()
  await expect(page.getByRole('tooltip')).toHaveText('Deploy OS')
  // The Actions column holds only the labelled mutation menu, the same width on every row.
  const triggers = [ready, changing, issue].map((row) => row.locator('.sw-server-row-actions').getByRole('button', { name: /^Actions for gpu-node-0/ }))
  for (const trigger of triggers) await expect(trigger).toHaveText('Actions')
  const triggerWidths = await Promise.all(triggers.map((trigger) => trigger.evaluate((button) => button.getBoundingClientRect().width)))
  expect(new Set(triggerWidths).size).toBe(1)
  await expect(ready.locator('.sw-server-row-actions').getByRole('link')).toHaveCount(0)
  await triggers[0].click()
  await expect(page.getByRole('menuitem', { name: 'Power', exact: true })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Deploy OS' })).toHaveCount(0)
  await page.keyboard.press('Escape')
  // Lock precedes the name; the RAM mark leads the attribute line below it.
  const nameLineOrder = await changing.locator('.sw-server-identity__name-line').evaluate((line) => (
    Array.from(line.children).map((child) => child.getAttribute('aria-label') ?? child.textContent?.trim())
  ))
  expect(nameLineOrder.slice(0, 2)).toEqual(['Locked', 'gpu-node-02'])
  const attributeStart = await changing.locator('.sw-server-identity__metadata').evaluate((line) => line.firstElementChild?.getAttribute('aria-label'))
  expect(attributeStart).toBe('RAM deployment')
  await expect(changing.locator('.sw-server-col--deployment').getByLabel('RAM deployment', { exact: true })).toHaveCount(0)
  const powerAction = ready.getByRole('button', { name: 'Power actions for gpu-node-01' })
  await expect(powerAction).toHaveText('On')
  expect(await powerAction.evaluate((button) => getComputedStyle(button).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)')
  expect(await powerAction.evaluate((button) => button.closest('td')?.classList.contains('sw-server-col--power'))).toBe(true)
  await powerAction.click()
  await expect(page.getByRole('dialog', { name: 'Power actions' })).toContainText('Current power state: Powered on.')
  await page.getByRole('dialog', { name: 'Power actions' }).getByRole('button', { name: 'Cancel' }).click()
  await expect(ready.getByLabel('2 more tags')).toHaveText('+2')
  const visibleTag = ready.getByText('east', { exact: true })
  await expect(visibleTag).toHaveClass(/sw-resource-tag/)
  await expect(visibleTag).toHaveCSS('border-radius', '4px')
  await expect(visibleTag).toHaveCSS('align-items', 'center')
  await expect(visibleTag).toHaveCSS('justify-content', 'center')
  await ready.getByRole('button', { name: 'Edit tags for gpu-node-01' }).click()
  const tagEditor = page.getByRole('dialog', { name: 'Edit tags' })
  await expect(tagEditor).toContainText('Edit the tags on gpu-node-01.')
  await tagEditor.getByRole('button', { name: 'Cancel' }).click()
  await expect(tagEditor).toHaveCount(0)

  await ready.getByRole('button', { name: 'Show details for gpu-node-01' }).click()
  const details = table.getByRole('row').filter({ hasText: 'SN0001' })
  await expect(details).toContainText('east, gpu, production, training')
  await expect(details.locator('td')).toHaveCSS('padding-top', '20px')
  await expect(details).toContainText('AMD EPYC 9554')

  await page.getByRole('button', { name: 'Active deployments', exact: true }).click()
  await expect(page).toHaveURL(/site=site-a.*view=changing|view=changing.*site=site-a/)
  await expect(table.getByText('gpu-node-02', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-01', { exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'All', exact: true }).click()
  await page.getByRole('button', { name: 'Deployable', exact: true }).click()
  await expect(table.getByText('gpu-node-01', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-02', { exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Needs attention', exact: true }).click()
  await expect(table.getByText('gpu-node-03', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-01', { exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'All', exact: true }).click()

  const search = page.getByRole('textbox', { name: 'Search Servers' })
  await search.fill('SN0002')
  await expect(page).toHaveURL(/q=SN0002/)
  await expect(table.getByText('gpu-node-02', { exact: true })).toBeVisible()
  await search.fill('training')
  await expect(page).toHaveURL(/q=training/)
  await expect(table.getByText('gpu-node-01', { exact: true })).toBeVisible()

  await page.getByLabel('Select gpu-node-01').check()
  await expect(page.getByText('1 selected')).toBeVisible()
  await search.fill('H100')
  await expect(page).toHaveURL(/q=H100/)
  await expect(page.getByText('1 selected')).toHaveCount(0)
  await expect(table.getByText('gpu-node-03', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-01', { exact: true })).toHaveCount(0)
  await expect(overview.getByRole('heading', { name: '4 managed servers in scope' })).toBeVisible()

  await search.fill('EPYC 9554')
  await expect(page.getByRole('heading', { name: 'No matching Servers' })).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page).toHaveURL('/servers?site=site-a')
  await expect(search).toHaveValue('')

  await page.getByRole('button', { name: /Filters/ }).click()
  await page.getByRole('checkbox', { name: 'Include absent projections' }).locator('..').click()
  await expect(page).toHaveURL(/includeAbsent=true/)
  await page.keyboard.press('Escape')
  const absent = table.getByRole('row').filter({ hasText: 'gpu-node-04' })
  await expect(absent).toBeVisible()
  await expect(absent.locator('.sw-server-hardware-summary')).toHaveText('Not reported')
  await expect(absent.locator('.sw-server-hardware-entry')).toHaveCount(0)
  await expect(absent.getByText('Unknown', { exact: true })).toBeVisible()
  const addTags = absent.getByRole('button', { name: 'Add tags to gpu-node-04' })
  await expect(addTags).toHaveText('Add tags')
  await expect(addTags).toHaveCSS('border-top-style', 'dashed')
  await expect(absent.getByText('No tags', { exact: true })).toHaveCount(0)
  await expect(absent.getByRole('link', { name: 'Review activity for gpu-node-04' })).toHaveAttribute('href', '/servers/srv-4/activity?site=site-a#activity-provider-events')
})

// `fill` types the whole query at once, so it never sees a commit land mid-typing. Typing key by key
// with pauses longer than the 300ms debounce commits the draft to the URL between keystrokes; the
// field must keep focus and every keystroke across those commits instead of being rebuilt.
test('discovery search keeps focus and every keystroke while the user types slowly', async ({ page }) => {
  await installApiFixtures(page, { readyServerCount: 1, extraTags: { 'srv-1': ['east', 'training'] } })
  await page.goto('/servers?site=site-a')
  const table = page.getByRole('table', { name: 'Servers' })
  const search = page.getByRole('textbox', { name: 'Search Servers' })
  await expect(table.getByText('gpu-node-01', { exact: true })).toBeVisible()

  await search.click()
  await search.pressSequentially('training', { delay: 400 })
  await expect(page).toHaveURL(/q=training/)
  await expect(search).toHaveValue('training')
  await expect(search).toBeFocused()
  await expect(table.getByText('gpu-node-01', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-02', { exact: true })).toHaveCount(0)

  // The URL holds the trimmed query, but the trailing space is part of what the user is still
  // typing, so committing `gpu` must not strip it from the field.
  await search.fill('')
  await expect(page).not.toHaveURL(/q=/)
  await search.pressSequentially('gpu ', { delay: 50 })
  await expect(page).toHaveURL(/q=gpu(&|$)/)
  await expect(search).toHaveValue('gpu ')
  await expect(search).toBeFocused()
  await search.pressSequentially('node')
  await expect(page).toHaveURL(/q=gpu\+node/)
  await expect(search).toHaveValue('gpu node')

  // A URL change the field did not make (Clear filters) still replaces the draft.
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page).toHaveURL('/servers?site=site-a')
  await expect(search).toHaveValue('')
})

test('deployed status uses one tone regardless of deployment provenance', async ({ page }) => {
  await installApiFixtures(page, { existingServerIds: ['srv-2'] })
  await page.goto('/servers?site=site-a')

  const table = page.getByRole('table', { name: 'Servers' })
  const verified = table.getByRole('row').filter({ hasText: 'gpu-node-01' }).locator('.sw-deployment-summary__state')
  const providerOnly = table.getByRole('row').filter({ hasText: 'gpu-node-02' }).locator('.sw-deployment-summary__state')
  const states = [verified, providerOnly]
  for (const state of states) await expect(state).toHaveText('Deployed')
  await expect(table.locator('.sw-deployment-summary__indicator')).toHaveCount(0)
  const colors = await Promise.all(states.map((state) => state.evaluate((element) => (
    getComputedStyle(element).color
  ))))
  expect(new Set(colors).size).toBe(1)
})

test('provider-only work links to the Activity section that records it', async ({ page }) => {
  await installApiFixtures(page, {
    providerWorkServerIds: { 'srv-1': 'releasing', 'srv-2': 'inspecting', 'srv-3': 'testing' },
  })
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto('/servers?site=site-a')

  const table = page.getByRole('table', { name: 'Servers' })
  const viewActivity = (name: string) => table.getByRole('row').filter({ hasText: name }).first().getByRole('link', { name: `View activity for ${name}` })
  await expect(viewActivity('gpu-node-01')).toHaveAttribute('href', '/servers/srv-1/activity?site=site-a#activity-related-operations')
  await expect(viewActivity('gpu-node-02')).toHaveAttribute('href', '/servers/srv-2/activity?site=site-a#activity-related-operations')
  await expect(viewActivity('gpu-node-03')).toHaveAttribute('href', '/servers/srv-3/activity?site=site-a#activity-provider-events')
  await expect(table.getByRole('link', { name: /^Monitor/ })).toHaveCount(0)

  // Hover without scrolling: the tooltip closes when the page scrolls under the pointer.
  const inspecting = viewActivity('gpu-node-02')
  await expect(inspecting).toBeInViewport()
  await inspecting.hover()
  await expect(page.getByRole('tooltip')).toHaveText('View activity · Related Operations')
  // A short viewport makes the Activity tab taller than the screen, so landing is observable.
  await page.setViewportSize({ width: 1280, height: 520 })
  await inspecting.click()
  await expect(page).toHaveURL('/servers/srv-2/activity?site=site-a#activity-related-operations')
  await expect(page.getByRole('heading', { name: 'Related Operations' })).toBeInViewport()
  await expect(page.getByRole('heading', { name: 'Current browser session' })).not.toBeInViewport()
})

test('in-progress rows stay still while the status spinner keeps moving with reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await installApiFixtures(page, { readyServerCount: 1, changingServerIds: ['srv-2'] })
  await page.goto('/servers?site=site-a')

  const table = page.getByRole('table', { name: 'Servers' })
  const changing = table.getByRole('row').filter({ hasText: 'gpu-node-02' })
  const spinner = changing.locator('.sw-deployment-summary__state .sw-progress-spinner')
  await expect(spinner).toBeVisible()
  const runningAnimations = (element: Element) => element.getAnimations().map((animation) => ({
    name: (animation as CSSAnimation).animationName,
    state: animation.playState,
    iterations: animation.effect?.getComputedTiming().iterations,
  }))
  expect(await spinner.evaluate(runningAnimations)).toEqual([{ name: 'spin', state: 'running', iterations: Infinity }])
  // Activity belongs to the Deployment status; animating the full row interferes with table scanning.
  expect(await changing.evaluate(runningAnimations)).toEqual([])
  const idle = table.getByRole('row').filter({ hasText: 'gpu-node-01' })
  expect(await idle.evaluate(runningAnimations)).toEqual([])
})

test('hardware facets, deterministic grouping, sorting, and URL fallback are shareable', async ({ page }) => {
  await installApiFixtures(page, {
    multiGpuServerIds: ['srv-3'],
    displayOnlyServerIds: ['srv-2'],
    extraTags: { 'srv-1': ['east'] },
  })
  await page.goto('/servers?site=site-a')

  await page.getByRole('button', { name: /Filters/ }).click()
  await expect(page.getByRole('checkbox', { name: /ASPEED Technology/ })).toHaveCount(0)
  await page.getByRole('checkbox', { name: 'NVIDIA (1)' }).locator('..').click()
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(/gpuVendor=NVIDIA/)
  const table = page.getByRole('table', { name: 'Servers' })
  await expect(table.getByText('gpu-node-03', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-01', { exact: true })).toHaveCount(0)
  const mixedGpuRow = table.getByRole('row').filter({ hasText: 'gpu-node-03' })
  const mixedGpuSummary = mixedGpuRow.locator('.sw-server-hardware-gpu')
  await expect(mixedGpuSummary.locator('.sw-server-hardware-value > span')).toHaveText(['12 GPUs', 'AMD + NVIDIA'])
  // The wider table scrolls the GPU slot into view first; a tooltip closes when its frame scrolls.
  await mixedGpuSummary.scrollIntoViewIfNeeded()
  await mixedGpuSummary.hover()
  await expect(page.getByRole('tooltip')).toHaveText('8 × AMD MI300X + 4 × NVIDIA H100')

  await page.goto('/servers?site=site-a&gpu=present&architecture=amd64%2Fgeneric&systemVendor=Supermicro&systemProduct=AS-8125GS-TNHR&zone=rack-a&pool=none&tag=east&tag=production&membership=assigned&health=up')
  await expect(table.getByText('gpu-node-01', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-02', { exact: true })).toHaveCount(0)
  await expect(table.getByText('gpu-node-03', { exact: true })).toHaveCount(0)

  await page.goto('/servers?site=site-a&gpu=none')
  await expect(table.getByText('gpu-node-02', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-04', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-01', { exact: true })).toHaveCount(0)

  await page.goto('/servers?site=site-a')
  await page.getByRole('button', { name: 'Display' }).click()
  await chooseSelectOption(page, 'Group Servers', 'GPU profile')
  await chooseSelectOption(page, 'Sort Servers', 'GPU count')
  await chooseSelectOption(page, 'Sort direction', 'Descending')
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(/group=gpu-profile/)
  await expect(page).toHaveURL(/sort=gpus/)
  await expect(page).toHaveURL(/dir=desc/)
  await expect(table.getByRole('row').filter({ hasText: '8 × AMD MI300X + 4 × NVIDIA H100' }).first()).toBeVisible()
  await expect(table.locator('tbody .sw-server-name').first()).toHaveText('gpu-node-03')

  await page.goto('/servers?site=site-a&page=99&health=invalid&group=invalid')
  await expect(page).toHaveURL('/servers?site=site-a')
  await expect(page.getByText('Showing 1–4 of 4 servers')).toBeVisible()
})

test('provisioner sync shows only when a Server is out of sync and filters through the URL', async ({ page }) => {
  await installApiFixtures(page, { serverSync: { 'srv-2': 'drifted', 'srv-3': 'requires_attention' } })
  await page.goto('/servers?site=site-a')

  const table = page.getByRole('table', { name: 'Servers' })
  const syncBadge = (name: string) => table.getByRole('row').filter({ hasText: name }).getByTestId('server-sync-badge')
  await expect(syncBadge('gpu-node-01')).toHaveCount(0)
  await expect(syncBadge('gpu-node-02')).toHaveText('Drift detected')
  await expect(syncBadge('gpu-node-03')).toHaveText('Needs attention')
  await syncBadge('gpu-node-03').focus()
  await expect(page.getByRole('tooltip')).toHaveText('MAAS refused the tag change.')

  await page.getByRole('button', { name: /Filters/ }).click()
  await chooseSelectOption(page, 'Filter provisioner sync', 'Out of sync')
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(/sync=out-of-sync/)
  await expect(table.getByText('gpu-node-02', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-03', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-01', { exact: true })).toHaveCount(0)

  await page.goto('/servers?site=site-a&sync=attention')
  await expect(table.getByText('gpu-node-03', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-02', { exact: true })).toHaveCount(0)

  await page.goto('/servers?site=site-a&sync=drifted')
  await expect(table.getByText('gpu-node-02', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-03', { exact: true })).toHaveCount(0)

  await page.goto('/servers?site=site-a&sync=unknown')
  await expect(page).toHaveURL('/servers?site=site-a')
})

test('hardware summary shows icon facts for reported capacity and excludes display controllers', async ({ page }) => {
  await installApiFixtures(page, { displayOnlyServerIds: ['srv-2'], cpuOnlyServerIds: ['srv-3'] })
  await page.goto('/servers?site=site-a')

  const table = page.getByRole('table', { name: 'Servers' })
  const computeRow = table.getByRole('row').filter({ hasText: 'gpu-node-01' }).first()
  const computeCPU = computeRow.getByRole('group', { name: 'CPU: AMD, 64 cores' })
  const computeRAM = computeRow.getByRole('group', { name: 'RAM: 512 GiB' })
  const computeGPU = computeRow.getByRole('group', { name: 'GPU: AMD, 8 GPUs' })
  await expect(computeRow.locator('.sw-server-hardware-entry')).toHaveCount(3)
  expect(await computeRow.locator('.sw-server-hardware-entry').evaluateAll((entries) => (
    entries.map((entry) => entry.getAttribute('aria-label'))
  ))).toEqual(['CPU: AMD, 64 cores', 'RAM: 512 GiB', 'GPU: AMD, 8 GPUs'])
  await expect(computeCPU.locator('.sw-server-hardware-value > span')).toHaveText(['64 cores', 'AMD'])
  await expect(computeRAM.locator('.sw-server-hardware-value > span')).toHaveText(['512 GiB', 'RAM'])
  await expect(computeGPU.locator('.sw-server-hardware-value > span')).toHaveText(['8 GPUs', 'AMD'])
  for (const entry of [computeCPU, computeRAM, computeGPU]) {
    await expect(entry.locator('svg')).toHaveCount(1)
    await expect(entry.locator('svg')).toHaveAttribute('aria-hidden', 'true')
  }

  await computeGPU.focus()
  await expect(page.getByRole('tooltip', { name: '8 × AMD MI300X', exact: true })).toBeVisible()
  await computeCPU.hover()
  await expect(page.getByRole('tooltip', { name: 'AMD EPYC 9554', exact: true })).toBeVisible()

  const displayRow = table.getByRole('row').filter({ hasText: 'gpu-node-02' }).first()
  await expect(displayRow.getByRole('group', { name: /^GPU:/ })).toHaveCount(0)
  await expect(displayRow.getByRole('group', { name: 'CPU: AMD, 64 cores' })).toBeVisible()
  await expect(displayRow.getByRole('group', { name: 'RAM: 512 GiB' })).toBeVisible()

  const cpuOnlyRow = table.getByRole('row').filter({ hasText: 'gpu-node-03' }).first()
  await expect(cpuOnlyRow.getByRole('group', { name: /^GPU:/ })).toHaveCount(0)
  await expect(cpuOnlyRow.getByRole('group', { name: 'CPU: AMD, 64 cores' })).toBeVisible()
  await expect(cpuOnlyRow.getByRole('group', { name: 'RAM: 512 GiB' })).toBeVisible()
  // The IP address leads and the MAC address follows; the labels are for assistive technology only.
  await expect(computeRow.locator('.sw-server-network-primary .mono')).toHaveText(/^\d+\.\d+\.\d+\.\d+$/)
  await expect(computeRow.locator('.sw-server-network-secondary .mono')).toHaveText(/^([0-9a-f]{2}:){5}[0-9a-f]{2}$/)
  await expect(computeRow.locator('.sw-server-network-identity')).toContainText('IP address')
  await expect(computeRow.locator('.sw-server-hardware-icon').first()).toHaveCSS('width', '24px')
  const rowBox = await computeRow.boundingBox()
  expect(rowBox).not.toBeNull()
  expect(rowBox?.height ?? Number.POSITIVE_INFINITY).toBeLessThanOrEqual(82)

  await page.goto('/servers?site=site-a&includeAbsent=true')
  const unreportedRow = table.getByRole('row').filter({ hasText: 'gpu-node-04' }).first()
  await expect(unreportedRow.locator('.sw-server-hardware-summary')).toHaveText('Not reported')
  await expect(unreportedRow.locator('.sw-server-hardware-entry')).toHaveCount(0)

  await page.goto('/servers/srv-1/summary?site=site-a')
  const capacity = page.getByRole('heading', { name: 'Capacity', exact: true }).locator('xpath=../../..')
  const computeCapacity = capacity.locator('.sw-server-capacity-item').filter({ hasText: 'Compute GPUs' })
  await expect(computeCapacity).toContainText('8 GPUs')
  await expect(computeCapacity).toContainText('8 × AMD MI300X')
  const displayCapacity = capacity.locator('.sw-server-capacity-item').filter({ hasText: 'Display GPUs' })
  await expect(displayCapacity).toContainText('1 GPU')
  await expect(displayCapacity).toContainText('1 × ASPEED Technology, Inc. ASPEED Graphics Family')

  const hardwareProfile = page.getByRole('heading', { name: 'Hardware profile', exact: true }).locator('xpath=../../..')
  await expect(hardwareProfile).toContainText('Compute GPUs')
  await expect(hardwareProfile).toContainText('Display GPUs')
})

test('generic compute names retain exact tooltip detail while display-only inventory stays hidden', async ({ page }) => {
  await installApiFixtures(page, {
    genericComputeServerIds: ['srv-1'],
    displayOnlyServerIds: ['srv-2'],
    cirrusDisplayOnlyServerIds: ['srv-3'],
  })
  await page.goto('/servers?site=site-a')

  const table = page.getByRole('table', { name: 'Servers' })
  const genericCompute = table.getByRole('row').filter({ hasText: 'gpu-node-01' }).first()
  const genericSummary = genericCompute.locator('.sw-server-hardware-gpu')
  // The PCI vendor name shortens to its brand; the tooltip keeps the provider's full text.
  await expect(genericSummary.locator('.sw-server-hardware-value > span')).toHaveText(['8 GPUs', 'AMD'])
  await genericSummary.focus()
  await expect(page.getByRole('tooltip', { name: '8 × Advanced Micro Devices, Inc. [AMD/ATI] AMD GPU', exact: true })).toBeVisible()

  const aspeedDisplay = table.getByRole('row').filter({ hasText: 'gpu-node-02' }).first()
  await expect(aspeedDisplay.locator('.sw-server-hardware-gpu')).toHaveCount(0)

  const cirrusDisplay = table.getByRole('row').filter({ hasText: 'gpu-node-03' }).first()
  await expect(cirrusDisplay.locator('.sw-server-hardware-gpu')).toHaveCount(0)
})
test('display preferences migrate once while grouping and sorting preserve selection', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('swallow.servers.group-by', JSON.stringify('zone'))
    localStorage.setItem('swallow.servers.density', JSON.stringify('comfortable'))
    localStorage.setItem('swallow.servers.page-size', JSON.stringify(25))
  })
  await installApiFixtures(page, { fleetSize: 60 })
  await page.goto('/servers?site=site-a')

  await expect(page).toHaveURL(/site=site-a.*group=zone|group=zone.*site=site-a/)
  await expect(page.getByText('Showing 1–25 of 60 servers')).toBeVisible()
  await page.getByLabel('Select gpu-node-04').click()
  await expect(page.getByRole('region', { name: 'Selection actions' })).toBeVisible()

  await page.getByRole('button', { name: 'Display' }).click()
  await expect(page.getByRole('combobox', { name: 'Table density' })).toContainText('Comfortable rows')
  await expect(page.getByRole('combobox', { name: 'Rows per page' })).toContainText('25 rows')
  await chooseSelectOption(page, 'Group Servers', 'No grouping')
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL('/servers?site=site-a')
  await page.waitForTimeout(50)
  await expect(page).toHaveURL('/servers?site=site-a')
  await expect(page.getByRole('region', { name: 'Selection actions' })).toBeVisible()

  await page.getByRole('button', { name: 'Display' }).click()
  await chooseSelectOption(page, 'Sort Servers', 'GPU count')
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(/sort=gpus/)
  await expect(page.getByRole('region', { name: 'Selection actions' })).toBeVisible()

  await page.goto('/servers')
  const allSitesRow = page.getByRole('row').filter({ hasText: 'compute-node-005' })
  await expect(allSitesRow).not.toContainText('Taipei Lab')
  await expect(allSitesRow.locator('.sw-server-col--identity').getByText('compute', { exact: true })).toBeVisible()
})

test('SSE reconnect resync keeps last-good rows through a refresh failure and recovers', async ({ page }) => {
  const requests: number[] = []
  await installApiFixtures(page, {
    serverListFailureRequestNumbers: [3],
    onServerListRequest: (count) => requests.push(count),
  })
  await page.goto('/servers?site=site-a')
  await expect(page.getByText('Live', { exact: true })).toBeVisible()
  await expect(page.getByRole('table', { name: 'Servers' }).getByText('gpu-node-01', { exact: true })).toBeVisible()

  await page.evaluate(() => {
    const sources = (window as typeof window & {
      __serverEventSources?: Array<{ emitError: (closed?: boolean) => void }>
    }).__serverEventSources
    sources?.at(-1)?.emitError(false)
  })
  await expect(page.getByText(/Reconnecting/)).toBeVisible()
  await page.evaluate(() => {
    const sources = (window as typeof window & {
      __serverEventSources?: Array<{ emitOpen: () => void }>
    }).__serverEventSources
    sources?.at(-1)?.emitOpen()
  })

  await expect(page.getByText("Couldn't refresh the Server inventory")).toBeVisible()
  await expect(page.getByRole('table', { name: 'Servers' }).getByText('gpu-node-01', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Retry' }).click()
  await expect(page.getByText("Couldn't refresh the Server inventory")).toHaveCount(0)
  await expect(page.getByText('Live', { exact: true })).toBeVisible()

  const beforeRemoved = requests.length
  await page.evaluate(() => {
    const sources = (window as typeof window & {
      __serverEventSources?: Array<{ emitMessage: (data: string) => void }>
    }).__serverEventSources
    sources?.at(-1)?.emitMessage(JSON.stringify({ type: 'removed', id: 'srv-1' }))
  })
  await expect.poll(() => requests.length).toBeGreaterThan(beforeRemoved)
  await expect(page.getByRole('table', { name: 'Servers' }).getByText('gpu-node-01', { exact: true })).toBeVisible()
  await page.evaluate(() => {
    const sources = (window as typeof window & {
      __serverEventSources?: Array<{ emitError: (closed?: boolean) => void }>
    }).__serverEventSources
    sources?.at(-1)?.emitError(true)
  })
  await expect(page.getByText(/Live updates unavailable/)).toBeVisible()
})

test('live updates reconnect with the current access token after the browser closes the stream', async ({ page }) => {
  await installApiFixtures(page)
  await page.goto('/servers?site=site-a')
  await expect(page.getByText('Live', { exact: true })).toBeVisible()
  const sourceCount = () => page.evaluate(() => (window as typeof window & { __serverEventSources?: unknown[] }).__serverEventSources?.length ?? 0)
  const before = await sourceCount()

  // A 401 for an expired access token makes the browser close the stream for good.
  await page.evaluate(() => {
    const sources = (window as typeof window & { __serverEventSources?: Array<{ emitError: (closed?: boolean) => void }> }).__serverEventSources
    sources?.at(-1)?.emitError(true)
  })
  await expect(page.getByText(/Live updates unavailable/)).toBeVisible()

  // The adapter opens a new stream after its backoff, carrying the Session's access token again.
  await expect.poll(sourceCount, { timeout: 5_000 }).toBeGreaterThan(before)
  const url = await page.evaluate(() => (window as typeof window & { __serverEventSources?: Array<{ url: string }> }).__serverEventSources?.at(-1)?.url ?? '')
  expect(new URL(url, 'http://localhost').searchParams.get('access_token')).toBe('e2e-token')
  await page.evaluate(() => {
    const sources = (window as typeof window & { __serverEventSources?: Array<{ emitOpen: () => void }> }).__serverEventSources
    sources?.at(-1)?.emitOpen()
  })
  await expect(page.getByText('Live', { exact: true })).toBeVisible()
})

test('a deployed Server swallow does not monitor reads Paused in the warning yellow with its reason', async ({ page }) => {
  // srv-1 is ready (an ordinary N/A); srv-2 is deployed but reported not_applicable, as when its Site's automation is off.
  await installApiFixtures(page, { readyServerCount: 1, serverHealth: { 'srv-2': 'not_applicable' } })
  await page.setViewportSize({ width: 1800, height: 900 })
  await page.goto('/servers?site=site-a')
  const table = page.getByRole('table', { name: 'Servers' })
  const status = (name: string) => table.getByRole('row').filter({ hasText: name }).first().locator('.sw-server-col--health .chakra-badge')
  await expect(status('gpu-node-01')).toHaveText('Health N/A')
  await expect(status('gpu-node-02')).toHaveText('Health Paused')
  const [ordinary, deployed] = await Promise.all(['gpu-node-01', 'gpu-node-02'].map((name) => status(name).evaluate((badge) => getComputedStyle(badge).color)))
  expect(deployed).not.toBe(ordinary)
  await status('gpu-node-02').hover()
  await expect(page.getByRole('tooltip', { name: "Swallow has not installed its Node Exporter on this deployed Server: its Site's automation is off.", exact: true })).toBeVisible()
  // The filter and the fleet summary keep the API's value: both Servers count as N/A.
  await expect(page.locator('.sw-server-fleet-overview [aria-label="Health"]')).toContainText('N/A2')
})

test('health reads Up, Down, Unknown, and N/A in badges, the fleet summary, and the shareable filter', async ({ page }) => {
  // srv-1 is ready (not monitored: N/A), srv-2 up, srv-3 monitored without an answer, srv-4 down.
  await installApiFixtures(page, { readyServerCount: 1, serverHealth: { 'srv-3': 'unknown' } })
  await page.setViewportSize({ width: 1800, height: 900 })
  await page.goto('/servers?site=site-a')

  const overview = page.locator('.sw-server-fleet-overview')
  for (const count of ['Up1', 'Down1', 'Unknown1', 'N/A1']) {
    await expect(overview.locator('[aria-label="Health"]')).toContainText(count)
  }
  // A Down Server outranks the warning that Unknown raises.
  await expect(overview).toHaveAttribute('data-tone', 'critical')

  const table = page.getByRole('table', { name: 'Servers' })
  const healthCell = (name: string) => table.getByRole('row').filter({ hasText: name }).first().locator('.sw-server-col--health')
  // The visible text is the label; a visually hidden prefix names the axis.
  const expected = [['gpu-node-01', 'N/A'], ['gpu-node-02', 'Up'], ['gpu-node-03', 'Unknown'], ['gpu-node-04', 'Down']] as const
  for (const [name, label] of expected) await expect(healthCell(name)).toHaveText(`Health ${label}`)
  // Colour supplements the text: each state has its own tone, and Unknown is not Down's red.
  const colors = await Promise.all(expected.map(([name]) => healthCell(name).locator('.chakra-badge').evaluate((badge) => getComputedStyle(badge).color)))
  expect(new Set(colors).size).toBe(4)

  // The previous tooltip lingers while it closes, so each one is found by its own text.
  await healthCell('gpu-node-03').locator('.chakra-badge').hover()
  await expect(page.getByRole('tooltip', { name: 'Swallow expects to monitor this Server but has no answer from its Node Exporter.', exact: true })).toBeVisible()
  await healthCell('gpu-node-01').locator('.chakra-badge').hover()
  await expect(page.getByRole('tooltip', { name: "Swallow does not monitor this Server (not deployed, locked, or its Site's automation is off).", exact: true })).toBeVisible()
  await healthCell('gpu-node-02').locator('.chakra-badge').hover()
  await expect(page.getByRole('tooltip', { name: /^Its Node Exporter answered the latest scrape\. Observed / })).toBeVisible()

  await page.getByRole('button', { name: 'Show details for gpu-node-01' }).click()
  const details = table.getByRole('row').filter({ hasText: 'SN0001' })
  const fact = (label: RegExp) => details.locator('dl > div').filter({ has: page.locator('dt', { hasText: label }) }).locator('dd')
  await expect(fact(/^Health$/)).toHaveText('N/A')
  await expect(fact(/^Health observed$/)).toHaveText('—')
  await expect(details).not.toContainText('Unobserved')

  await page.getByRole('button', { name: /Filters/ }).click()
  await chooseSelectOption(page, 'Filter Server health', 'Unknown')
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL('/servers?site=site-a&health=unknown')
  await expect(table.getByText('gpu-node-03', { exact: true })).toBeVisible()
  await expect(page.getByText('Showing 1–1 of 1 server')).toBeVisible()

  await page.getByRole('button', { name: /Filters/ }).click()
  await chooseSelectOption(page, 'Filter Server health', 'N/A')
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL('/servers?site=site-a&health=not-applicable')
  await expect(table.getByText('gpu-node-01', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-03', { exact: true })).toHaveCount(0)

  // A bookmark from before health was classified keeps working: unobserved now means Unknown.
  await page.goto('/servers?site=site-a&health=unobserved')
  await expect(page).toHaveURL('/servers?site=site-a&health=unknown')
  await expect(table.getByText('gpu-node-03', { exact: true })).toBeVisible()
  await expect(table.getByText('gpu-node-02', { exact: true })).toHaveCount(0)
})

test('a live change re-reads only the Server whose health it can move', async ({ page }) => {
  await installApiFixtures(page)
  await page.setViewportSize({ width: 1800, height: 900 })
  await page.goto('/servers?site=site-a')
  await expect(page.getByText('Live', { exact: true })).toBeVisible()
  const table = page.getByRole('table', { name: 'Servers' })
  const row = (name: string) => table.getByRole('row').filter({ hasText: name }).first()
  const healthCell = (name: string) => row(name).locator('.sw-server-col--health')
  await expect(healthCell('gpu-node-01')).toHaveText('Health Up')

  // Read the Servers as the API shows them before counting the re-reads the page makes itself.
  const [srv1, srv2] = await page.evaluate(() => Promise.all(['srv-1', 'srv-2'].map((id) => fetch(`/api/v1/servers/${id}`).then((response) => response.json()))))
  // After a release the API reads srv-1 ready and no longer monitored.
  const released = {
    ...srv1,
    status: { ...srv1.status, deployment: null, provisioning: { ...srv1.status.provisioning, state: 'ready', providerState: 'Ready' }, health: { state: 'not_applicable', observedAt: null } },
  }
  // A Server the page has not seen yet, monitored but without an answer.
  const joined = {
    ...srv2,
    id: 'srv-9',
    status: { ...srv2.status, hostname: 'gpu-node-09', fqdn: 'gpu-node-09.lab.example', health: { state: 'unknown', observedAt: null } },
  }
  const reads: string[] = []
  await page.route('**/api/v1/servers/*', async (route) => {
    const id = new URL(route.request().url()).pathname.split('/').pop() ?? ''
    if (route.request().method() !== 'GET') return route.fallback()
    reads.push(id)
    if (id === 'srv-1') return route.fulfill({ json: released })
    if (id === 'srv-9') return route.fulfill({ json: joined })
    return route.fallback()
  })
  // The stream never classifies health: every upsert carries `status.health: null`.
  const emitUpsert = (server: { status: Record<string, unknown> }) => page.evaluate((frame) => {
    const sources = (window as typeof window & { __serverEventSources?: Array<{ emitMessage: (data: string) => void }> }).__serverEventSources
    sources?.at(-1)?.emitMessage(frame)
  }, JSON.stringify({ type: 'upsert', server: { ...server, status: { ...server.status, health: null } } }))

  // A change that cannot move health patches the row, keeps its health, and reads nothing.
  await emitUpsert({ ...srv2, status: { ...srv2.status, provisioning: { ...srv2.status.provisioning, deployedImageName: 'Ubuntu 24.04 LTS (renamed)' } } })
  await expect(row('gpu-node-02')).toContainText('Ubuntu 24.04 LTS (renamed)')
  await expect(healthCell('gpu-node-02')).toHaveText('Health Up')
  expect(reads).toEqual([])

  // A release changes the provisioning state, so that one Server is re-read and turns N/A.
  await emitUpsert(released)
  await expect(row('gpu-node-01').getByText('Ready', { exact: true })).toBeVisible()
  await expect(healthCell('gpu-node-01')).toHaveText('Health N/A')
  expect(reads).toEqual(['srv-1'])
  await expect(page.locator('.sw-server-fleet-overview [aria-label="Health"]')).toContainText('N/A1')

  // A new Server joins with the health its re-read classifies.
  await emitUpsert(joined)
  await expect(healthCell('gpu-node-09')).toHaveText('Health Unknown')
  expect(reads).toEqual(['srv-1', 'srv-9'])
})

test('the Server detail re-reads only its projection when a live change can move its health', async ({ page }) => {
  const detailReads: string[] = []
  await installApiFixtures(page)
  await page.route('**/api/v1/servers/srv-1/provisioner-detail', async (route) => {
    detailReads.push(route.request().url())
    await route.fallback()
  })
  await page.goto('/servers/srv-1/summary?site=site-a')
  // The header and the Current state card both show the badge.
  await expect(page.getByText('Health Up', { exact: true })).toHaveCount(2)
  await expect.poll(() => detailReads.length).toBe(1)

  const srv1 = await page.evaluate(() => fetch('/api/v1/servers/srv-1').then((response) => response.json()))
  const locked = { ...srv1, status: { ...srv1.status, provisioning: { ...srv1.status.provisioning, locked: true }, health: { state: 'not_applicable', observedAt: null } } }
  let projectionReads = 0
  await page.route('**/api/v1/servers/srv-1', async (route) => {
    projectionReads += 1
    await route.fulfill({ json: locked })
  })
  await page.evaluate((frame) => {
    const sources = (window as typeof window & { __serverEventSources?: Array<{ emitMessage: (data: string) => void }> }).__serverEventSources
    sources?.at(-1)?.emitMessage(frame)
  }, JSON.stringify({ type: 'upsert', server: { ...locked, status: { ...locked.status, health: null } } }))

  await expect(page.getByText('Health N/A', { exact: true })).toHaveCount(2)
  expect(projectionReads).toBe(1)
  expect(detailReads).toHaveLength(1)
})

test('mobile cards preserve operational and hardware facts without horizontal overflow', async ({ page }) => {
  await installApiFixtures(page, {
    readyServerCount: 1,
    changingServerIds: ['srv-2'],
    deployedImageNames: { 'srv-3': 'Ubuntu 24.04 LTS ROCm Enterprise Accelerator Image' },
    extraTags: { 'srv-1': ['east', 'training'] },
    serverSync: { 'srv-3': 'drifted' },
  })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/servers?site=site-a')
  await expect(page.getByRole('article').filter({ hasText: 'gpu-node-03' }).getByTestId('server-sync-badge')).toHaveText('Drift detected')

  const card = page.getByRole('article').filter({ hasText: 'gpu-node-01' })
  await expect(card.getByRole('group', { name: 'CPU: AMD, 64 cores' }).locator('.sw-server-hardware-value > span')).toHaveText(['64 cores', 'AMD'])
  await expect(card.getByRole('group', { name: 'RAM: 512 GiB' }).locator('.sw-server-hardware-value > span')).toHaveText(['512 GiB', 'RAM'])
  await expect(card.getByRole('group', { name: 'GPU: AMD, 8 GPUs' }).locator('.sw-server-hardware-value > span')).toHaveText(['8 GPUs', 'AMD'])
  await expect(card.locator('.sw-server-hardware-entry')).toHaveCount(3)
  await expect(card.getByText('Zone', { exact: true })).toBeVisible()
  await expect(card.getByText('rack-a', { exact: true }).first()).toBeVisible()
  // Pool is the swallow Pool, not the provisioner's resource pool; this Server is in none, so an admin sees the Set control.
  await expect(card.getByText('Pool', { exact: true })).toBeVisible()
  await expect(card.locator('dt', { hasText: /^Pool$/ }).locator('xpath=following-sibling::dd').getByRole('button', { name: 'Set pool for gpu-node-01' })).toHaveText('Set')
  await expect(card.getByRole('button', { name: 'Edit tags for gpu-node-01' })).toBeVisible()
  const powerAction = card.getByRole('button', { name: 'Power actions for gpu-node-01' })
  await expect(powerAction).toHaveText('On')
  expect(await powerAction.evaluate((button) => {
    const identity = button.closest('.sw-server-identity')
    const tags = identity?.querySelector('.sw-server-tag-summary')
    return Boolean(identity && tags && (button.compareDocumentPosition(tags) & Node.DOCUMENT_POSITION_FOLLOWING))
  })).toBe(true)
  const deployAction = card.getByRole('button', { name: 'Deploy OS for gpu-node-01' })
  await expect(deployAction).toHaveText('Deploy OS')
  await expect(deployAction.locator('svg')).toHaveCount(1)
  await expect(card.getByRole('button', { name: 'Actions for gpu-node-01', exact: true })).toHaveText('Actions')
  await card.locator('summary', { hasText: 'More details' }).click()
  await expect(card).toContainText('Operational context · Health')
  await expect(card).toContainText('platform-a')
  await expect(card).toContainText('SN0001')
  await expect(card).toContainText('8 × AMD MI300X')
  await expect(card).toContainText('east, gpu, production, training')

  const wrappedImage = page.getByRole('article').filter({ hasText: 'gpu-node-03' }).locator('.sw-deployment-summary__image')
  await expect(wrappedImage).toHaveCSS('white-space', 'normal')
  expect(await wrappedImage.evaluate((image) => image.getBoundingClientRect().height)).toBeGreaterThan(20)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await card.getByLabel('Mobile selection: gpu-node-01').check()
  await expect(page.getByRole('region', { name: 'Selection actions' })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)

  const name = card.getByRole('link', { name: 'gpu-node-01', exact: true })
  await name.focus()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL('/servers/srv-1/summary?site=site-a')
})

test('13-inch layout prioritizes core columns and reveals context when space permits', async ({ page }) => {
  await installApiFixtures(page, {
    failedServerIds: ['srv-1'],
    changingServerIds: ['srv-3'],
    displayOnlyServerIds: ['srv-1'],
    deployedImageNames: { 'srv-2': 'Ubuntu 24.04 LTS ROCm Enterprise Accelerator Image' },
  })
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.goto('/servers?site=site-a')

  const table = page.getByRole('table', { name: 'Servers' })
  await expect(table).toBeVisible()
  for (const heading of ['Power', 'Server', 'Network', 'Deployment', 'Hardware', 'Zone', 'Pool']) {
    await expect(table.getByRole('columnheader', { name: heading, exact: true })).toBeVisible()
  }
  await expect(table.getByRole('columnheader', { name: 'Placement', exact: true })).toHaveCount(0)
  const serverHeader = table.getByRole('columnheader', { name: 'Server', exact: true })
  expect(await serverHeader.evaluate((header) => header.nextElementSibling?.textContent?.trim())).toBe('Network')
  await expect(table.getByRole('columnheader', { name: 'Signals', exact: true })).toHaveCount(0)
  await expect(table.getByRole('columnheader', { name: 'Health', exact: true })).toBeVisible()
  await expect(table.getByRole('columnheader', { name: 'Platform', exact: true })).toHaveCount(0)
  // Server and Deployment split the width the fixed columns leave, never below their 14rem minimum.
  const [serverColumnWidth, deploymentWidth, networkWidth] = await Promise.all(['Server', 'Deployment', 'Network'].map((name) => (
    table.getByRole('columnheader', { name, exact: true }).evaluate((header) => header.getBoundingClientRect().width)
  )))
  expect(Math.abs(serverColumnWidth - deploymentWidth)).toBeLessThanOrEqual(1)
  expect(serverColumnWidth).toBeGreaterThanOrEqual(223)
  expect(Math.abs(networkWidth - 172)).toBeLessThanOrEqual(1)

  const providerFailed = table.getByRole('row').filter({ hasText: 'gpu-node-01' }).first()
  // The CPU, RAM, and GPU slots sit side by side on one line, the missing GPU slot included.
  const hardwareSlotTops = await providerFailed.locator('.sw-server-hardware-slot')
    .evaluateAll((slots) => slots.map((slot) => Math.round(slot.getBoundingClientRect().top)))
  expect(hardwareSlotTops).toHaveLength(3)
  expect(new Set(hardwareSlotTops).size).toBe(1)
  await expect(providerFailed.getByRole('group', { name: 'GPU not reported' })).toHaveText('—GPU')
  const detailsButton = providerFailed.getByRole('button', { name: 'Show details for gpu-node-01' })
  const detailsHeader = table.getByRole('columnheader', { name: 'Row details' })
  await expect(detailsHeader).toBeVisible()
  await expect(providerFailed.locator('.sw-col-details').getByRole('button', { name: 'Show details for gpu-node-01' })).toBeVisible()
  await expect(providerFailed.locator('.sw-server-col--identity').getByRole('button', { name: 'Show details for gpu-node-01' })).toHaveCount(0)
  await expect(providerFailed.locator('.sw-server-row-actions').getByRole('button', { name: 'Show details for gpu-node-01' })).toHaveCount(0)
  expect(await detailsHeader.evaluate((header) => header.previousElementSibling?.getAttribute('aria-label'))).toBe('Row selection')
  expect(await detailsHeader.evaluate((header) => header.nextElementSibling?.textContent?.trim())).toBe('Power')
  expect(await table.getByRole('columnheader', { name: 'Power', exact: true }).evaluate((header) => header.nextElementSibling?.textContent?.trim())).toBe('Health')
  await expect(detailsButton).toBeVisible()
  const [serverNameBox, serverNameCopyBox] = await Promise.all([
    providerFailed.locator('.sw-server-name').boundingBox(),
    providerFailed.getByRole('button', { name: 'Copy Server name' }).boundingBox(),
  ])
  if (!serverNameBox || !serverNameCopyBox) throw new Error('Server name or copy action is missing')
  const serverNameCopyGap = serverNameCopyBox.x - (serverNameBox.x + serverNameBox.width)
  expect(serverNameCopyGap).toBeGreaterThanOrEqual(0)
  expect(serverNameCopyGap).toBeLessThanOrEqual(6)
  // Power has its own column before Server; the Server cell keeps the name and tags only.
  const powerPlacement = await providerFailed.locator('.sw-server-col--power').evaluate((cell) => {
    const button = cell.querySelector('.sw-power-button')
    if (!(button instanceof HTMLElement)) throw new Error('Power action button is missing')
    return { startGap: button.getBoundingClientRect().left - cell.getBoundingClientRect().left }
  })
  await expect(providerFailed.locator('.sw-server-col--identity .sw-power-button')).toHaveCount(0)
  await expect(providerFailed.locator('.sw-server-col--power .sw-power-button')).toHaveText('On')
  await expect(providerFailed.locator('.sw-server-col--power .sw-power-button svg')).toHaveCount(1)
  const identityControlGeometry = await providerFailed.evaluate((row) => {
    const button = row.querySelector('.sw-server-col--power .sw-power-button')
    const tag = row.querySelector('.sw-server-col--identity .sw-resource-tag')
    if (!(button instanceof HTMLElement) || !(tag instanceof HTMLElement)) throw new Error('Identity controls are missing')
    const sharedHeight = getComputedStyle(document.documentElement).getPropertyValue('--sw-server-identity-control-height').trim()
    return {
      buttonHeight: button.getBoundingClientRect().height,
      tagHeight: tag.getBoundingClientRect().height,
      buttonContentFits: button.scrollHeight <= button.clientHeight && button.scrollWidth <= button.clientWidth,
      sharedHeight,
    }
  })
  expect(identityControlGeometry).toEqual({
    buttonHeight: 24,
    tagHeight: 24,
    buttonContentFits: true,
    sharedHeight: '1.5rem',
  })
  const powerButton = providerFailed.locator('.sw-server-col--power .sw-power-button')
  await powerButton.focus()
  expect(await powerButton.evaluate((button) => {
    const style = getComputedStyle(button)
    return style.outlineStyle !== 'none' || style.boxShadow !== 'none'
  })).toBe(true)
  expect(powerPlacement.startGap).toBeLessThanOrEqual(12)

  await expect(providerFailed).toContainText('192.168.40.21')
  await expect(providerFailed).toContainText('02:00:00:00:00:01')
  for (const value of ['192.168.40.21', '02:00:00:00:00:01']) {
    const fact = providerFailed.getByText(value, { exact: true })
    expect(await fact.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true)
  }
  for (const label of ['Copy IP address', 'Copy MAC address']) {
    const copyButton = providerFailed.getByRole('button', { name: label })
    const geometry = await copyButton.evaluate((button) => {
      const value = button.previousElementSibling
      if (!(value instanceof HTMLElement)) throw new Error('Copy button is not adjacent to its value')
      const buttonRect = button.getBoundingClientRect()
      const valueRect = value.getBoundingClientRect()
      return { width: buttonRect.width, gap: buttonRect.left - valueRect.right }
    })
    expect(geometry.width).toBe(24)
    expect(geometry.gap).toBeLessThanOrEqual(4)
  }
  await expect(providerFailed).not.toContainText('gpu-node-01.lab.example')
  await expect(providerFailed.getByText('Failed', { exact: true })).toBeVisible()
  const hardwareGeometry = await providerFailed.locator('.sw-server-col--hardware').evaluate((cell) => {
    const content = cell.querySelector('.sw-server-hardware-summary')
    if (!(content instanceof HTMLElement)) throw new Error('Hardware summary is missing')
    return {
      cellRight: cell.getBoundingClientRect().right,
      contentRight: content.getBoundingClientRect().right,
    }
  })
  await expect(providerFailed.locator('.sw-server-hardware-gpu')).toHaveCount(0)
  await expect(providerFailed.getByRole('group', { name: 'CPU: AMD, 64 cores' })).toBeVisible()
  await expect(providerFailed.getByRole('group', { name: 'RAM: 512 GiB' })).toBeVisible()
  expect(hardwareGeometry.contentRight).toBeLessThanOrEqual(hardwareGeometry.cellRight)
  await expect(providerFailed.getByRole('link', { name: 'Review activity for gpu-node-01' })).toHaveAttribute('href', '/servers/srv-1/activity?site=site-a#activity-provider-events')
  const changing = table.getByRole('row').filter({ hasText: 'gpu-node-03' }).first()
  await expect(changing.getByRole('link', { name: 'View workflow for gpu-node-03' })).toBeVisible()
  for (const [cellClass, control] of [
    ['.sw-server-col--deployment', 'a'],
    ['.sw-server-row-actions', 'button'],
  ] as const) {
    const geometry = await changing.locator(cellClass).evaluate((cell, selector) => {
      const target = cell.querySelector(selector)
      if (!target) throw new Error(`${selector} is missing`)
      return { cellRight: cell.getBoundingClientRect().right, controlRight: target.getBoundingClientRect().right }
    }, control)
    expect(geometry.controlRight).toBeLessThanOrEqual(geometry.cellRight)
  }
  const deployed = table.getByRole('row').filter({ hasText: 'gpu-node-02' }).first()
  // An idle deployed Server gets no contextual icon; its host name already opens the Summary.
  await expect(deployed.locator('.sw-server-col--deployment').getByRole('link')).toHaveCount(0)
  await expect(deployed.getByText('Deployed', { exact: true })).toBeVisible()
  const deployedImage = deployed.getByText('Ubuntu 24.04 LTS ROCm Enterprise Accelerator Image', { exact: true })
  await expect(deployedImage).toBeVisible()
  await expect(deployedImage).not.toHaveAttribute('data-scope', 'badge')
  const imageOverflow = await deployedImage.evaluate((image) => ({
    clientWidth: image.clientWidth,
    scrollWidth: image.scrollWidth,
    whiteSpace: getComputedStyle(image).whiteSpace,
  }))
  expect(imageOverflow.whiteSpace).toBe('nowrap')
  expect(imageOverflow.scrollWidth).toBeGreaterThan(imageOverflow.clientWidth)
  await deployedImage.scrollIntoViewIfNeeded()
  await deployedImage.hover()
  await expect(page.getByRole('tooltip')).toHaveText('Ubuntu 24.04 LTS ROCm Enterprise Accelerator Image')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)

  await page.setViewportSize({ width: 1800, height: 900 })
  for (const heading of ['Health']) {
    await expect(table.getByRole('columnheader', { name: heading, exact: true })).toBeVisible()
  }
  await expect(table.getByRole('columnheader', { name: 'Platform', exact: true })).toHaveCount(0)
})
