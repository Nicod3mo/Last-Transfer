import { expect, test } from '@playwright/test';

const stat = (page, name) => page.locator(`#stat-${name}`);

async function command(page, text) {
  await page.locator('#command').fill(text);
  await page.locator('#command').press('Enter');
}

test('a 60-second hold saves all eight riders for 20 onboard passenger-minutes', async ({ page }, testInfo) => {
  await page.goto('/?hold=60&t=24:00:30');
  await expect(page.locator('body')).toHaveAttribute('data-mode', 'map');
  await expect(page.locator('#map canvas').first()).toBeVisible();
  // A canvas clipped by a collapsed container still counts as "visible", so
  // check that the map really has room to draw.
  const mapBox = await page.locator('#map').boundingBox();
  expect(mapBox.height).toBeGreaterThan(200);
  expect(mapBox.width).toBeGreaterThan(200);
  await expect(page.locator('#hold')).toHaveValue('60');
  await expect(stat(page, 'reach')).toHaveText('24:01:00');
  await expect(stat(page, 'depart')).toHaveText('24:01:00');
  await expect(stat(page, 'riders')).toHaveText('8 of 8');
  await expect(stat(page, 'cost')).toHaveText('20');
  await expect(page.locator('#clock')).toHaveText('24:00:30');
  // Set after deck.gl has drawn the replay's layers on the map.
  await expect(page.locator('body')).toHaveAttribute('data-map-ready', 'true');
  await expect(page.locator('#map-loading')).toBeHidden();
  await page.screenshot({ path: testInfo.outputPath('map-hold-60.png') });
});

test('the slider, scrubber and text command drive one scenario', async ({ page }) => {
  await page.goto('/?t=23:59:00');
  await expect(stat(page, 'riders')).toHaveText('0 of 8');

  await command(page, 'hold N2 59s');
  await expect(page.locator('#hold')).toHaveValue('59');
  await expect(stat(page, 'riders')).toHaveText('0 of 8');
  await expect(stat(page, 'cost')).toHaveText('19.67');
  await expect(page).toHaveURL(/[?&]hold=59\b/);

  await page.locator('#hold').fill('60');
  await expect(page.locator('#hold-out')).toHaveText('60 s');
  await expect(stat(page, 'riders')).toHaveText('8 of 8');
  await expect(page).toHaveURL(/[?&]hold=60\b/);

  await page.locator('#scrubber').fill(String(24 * 3600 + 30));
  await expect(page.locator('#clock')).toHaveText('24:00:30');
  await expect(page.locator('#status')).toContainText('walking');

  await command(page, 'hold R1 60s');
  await expect(page.locator('#command-error')).toContainText('Only N2');
  await expect(page.locator('#hold')).toHaveValue('60');
});

test('a copied link restores the bundled scenario and its hold', async ({ page, context }) => {
  await page.goto('/?t=24:00:00');
  await command(page, 'hold N2 60s');
  await expect(stat(page, 'riders')).toHaveText('8 of 8');
  await page.locator('#copy-link').click();
  const link = await page.locator('#copy-link').getAttribute('data-link');
  expect(link).toMatch(/[?&]hold=60\b/);

  const restored = await context.newPage();
  await restored.goto(link);
  await expect(restored.locator('#hold')).toHaveValue('60');
  await expect(restored.locator('#stat-riders')).toHaveText('8 of 8');
  await expect(restored.locator('#clock')).toHaveText('24:00:00');
});

test('shows a timetable when WebGL is unavailable', async ({ page }, testInfo) => {
  await page.addInitScript(() => {
    const getContext = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (type, ...rest) {
      return /webgl/i.test(String(type)) ? null : getContext.call(this, type, ...rest);
    };
  });
  await page.goto('/?hold=60');
  await expect(page.locator('body')).toHaveAttribute('data-mode', 'timetable');
  await expect(page.locator('#webgl-notice')).toBeVisible();
  await expect(page.locator('#timetable')).toContainText('24:01:00');
  await expect(page.locator('#timetable')).toContainText('With 60 s hold');
  await expect(stat(page, 'riders')).toHaveText('8 of 8');
  await expect(page.locator('#map canvas')).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath('timetable-hold-60.png') });
});

test('serves the bundled feed and the health check', async ({ request }) => {
  const feed = await request.get('/downloads/port-meridian-gtfs.zip');
  expect(feed.ok()).toBeTruthy();
  expect(feed.headers()['content-type']).toBe('application/zip');
  const health = await request.get('/health');
  expect(await health.json()).toEqual({ status: 'ok' });
});
