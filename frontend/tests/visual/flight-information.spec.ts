import {expect, test} from "@playwright/test";
import {flightInformationDetail} from "../../src/visual-tests/flight-information-fixture";

const detailURL = "**/api/aman/airports/EKCH/flights/SAS1778/detail";

for (const width of [1920, 1280, 1024]) {
  test(`shows the full basic estimate reason in the holding row at ${width}px`, async ({page}, testInfo) => {
    await page.setViewportSize({width, height: 1080});
    await page.goto("/visual-tests/flight-information-preview.html?basic");
    const reason = page.getByLabel("Basic estimate reason", {exact: true});
    await expect(reason).toHaveText("Prediction provider unavailable; using surveillance and terminal geometry.");
    await expect(reason).toBeVisible();
    await expect(page.getByRole("button", {name: "Technical evidence"})).toHaveAttribute("aria-expanded", "false");
    const summary = page.getByLabel("Flight information summary");
    await page.evaluate(() => document.fonts.ready);
    expect(await reason.evaluate(element => element.scrollWidth <= element.clientWidth && element.scrollHeight <= element.clientHeight)).toBe(true);
    expect(await summary.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
    const [holding, close] = await Promise.all([page.getByLabel("Holding information").boundingBox(), page.getByTestId("flight-detail-close-panel").boundingBox()]);
    expect(holding!.y + holding!.height).toBeCloseTo(close!.y + close!.height, 0);
    await summary.screenshot({path: testInfo.outputPath(`flight-information-basic-${width}.png`), animations: "disabled"});
  });
}

test("keeps the compact marker without a reason tooltip and opens information by keyboard and touch", async ({page}) => {
  await page.goto("/visual-tests/flight-information-preview.html?targets&basic");
  const targets = page.getByRole("region", {name: "Aircraft target previews"}).getByRole("button");
  for (const target of await targets.all()) {
    await expect(target).toContainText("SAS1778≈");
    await expect(target).toHaveAccessibleName(/; Basic estimate(?:;|$)/);
    await expect(target).not.toHaveAccessibleName(/Prediction provider unavailable/);
    const marker = target.getByText("≈", {exact: true});
    const [targetBox, markerBox] = await Promise.all([target.boundingBox(), marker.boundingBox()]);
    expect(markerBox!.x + markerBox!.width).toBeLessThanOrEqual(targetBox!.x + targetBox!.width);
    const callsign = target.getByText("SAS1778", {exact: false}).first();
    expect(await callsign.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
  }
  await page.clock.install();
  await targets.nth(1).hover();
  await page.clock.runFor(1000);
  await expect(page.getByRole("tooltip")).toHaveCount(0);
  await targets.nth(1).focus();
  await page.clock.runFor(1000);
  await expect(page.getByRole("tooltip")).toHaveCount(0);
  await expect(targets.nth(1)).not.toHaveAttribute("title");
  await expect(targets.nth(1).locator("[title]")).toHaveCount(0);
  await page.keyboard.press("Enter");
  await expect(page.getByLabel("Basic estimate reason")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(targets.nth(1)).toBeFocused();
  const touch = await page.context().browser()!.newContext({hasTouch: true, viewport: {width: 1024, height: 768}});
  const touchPage = await touch.newPage();
  await touchPage.goto("/visual-tests/flight-information-preview.html?targets&basic");
  await touchPage.getByRole("button", {name: /Select SAS1778/}).first().tap();
  await expect(touchPage.getByLabel("Basic estimate reason")).toBeVisible();
  await touch.close();
});

for (const width of [1920, 1280, 1024]) {
  test(`keeps the holding row proportional to the Figma strip at ${width}px`, async ({page}, testInfo) => {
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await page.setViewportSize({width, height: 1080});
    await page.route(detailURL, async (route) => {
      expect(route.request().headers().authorization).toBe("Bearer visual-preview");
      await route.fulfill({json: flightInformationDetail});
    });
    await page.goto("/visual-tests/flight-information-preview.html?api");
    const summary = page.getByLabel("Flight information summary");
    const holding = page.getByLabel("Holding information");
    await expect(page.getByLabel("Holding EAT", {exact: true})).toHaveText("21:31:30");
    await page.evaluate(() => document.fonts.ready);

    await expect(page.getByLabel("Holding fix", {exact: true})).toHaveText("ROSBI");
    await expect(page.getByLabel("Expected holding duration")).toHaveText("11:30");
    await expect(holding).toContainText("UTC");
    await expect(page.getByLabel("Initial runway ETA")).toHaveText("21:27:37");
    await expect(page.getByLabel("Current runway ETA")).toHaveText("21:29:03");
    await expect(page.getByLabel("Current runway STA")).toHaveText("21:40:00");
    await expect(page.getByLabel("Current total delay")).toHaveText("+10′57″");
    await expect(page.getByLabel("Current accumulated delay")).toHaveText("−1′26″");
    for (const field of ["Initial STA-FF", "Current STA-FF", "Initial runway STA", "Initial total delay", "Initial accumulated delay"]) {
      await expect(page.getByLabel(field, {exact: true})).toBeEmpty();
    }
    await expect(page.getByRole("button", {name: "Technical evidence"})).toHaveAttribute("aria-expanded", "false");

    const rowBox = (await holding.boundingBox())!;
    const timingBox = (await page.getByLabel("Current runway ETA").boundingBox())!;
    // A holding row should occupy one strip row, including when the strip
    // scales down. A fixed 44px row fails this at laptop viewport widths.
    expect(Math.abs(rowBox.height - timingBox.height)).toBeLessThan(1.5);
    const holdingFont = await holding.evaluate((element) => getComputedStyle(element).fontSize);
    await expect(summary.getByText("ETA-FF", {exact: true})).toHaveCSS("font-size", holdingFont);
    expect(rowBox.y).toBeGreaterThanOrEqual(timingBox.y + timingBox.height);
    const closePanel = (await page.getByTestId("flight-detail-close-panel").boundingBox())!;
    const closeButton = (await page.getByRole("button", {name: "Close flight detail"}).boundingBox())!;
    const stripTop = (await summary.getByText("Trajectory", {exact: true}).boundingBox())!.y;
    await expect(page.getByRole("button", {name: "Close flight detail"})).toHaveCSS("outline-style", "none");
    await expect(page.getByRole("button", {name: "Close flight detail"})).toHaveCSS("border-width", "0px");
    // The action column spans the strip and holding row, with the original
    // Figma insets. No unused holding-row background extends beneath Close.
    expect(closePanel.y).toBeCloseTo(stripTop, 0);
    expect(closePanel.y + closePanel.height).toBeCloseTo(rowBox.y + rowBox.height, 0);
    expect(rowBox.x + rowBox.width).toBeCloseTo(closePanel.x, 0);
    expect(closePanel.width / (await summary.boundingBox())!.width).toBeCloseTo(80 / 1658, 3);
    expect((closeButton.x - closePanel.x) / closePanel.width).toBeCloseTo(6 / 80, 2);
    expect((closePanel.y + closePanel.height - closeButton.y - closeButton.height) / closePanel.width).toBeCloseTo(13 / 80, 2);
    expect(await summary.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
    for (const field of ["Current runway ETA", "Current runway STA", "Current total delay", "Holding EAT", "Expected holding duration"]) {
      const overflow = await page.getByLabel(field, {exact: true}).evaluate((element) => {
        const text = document.createRange();
        text.selectNodeContents(element);
        const textBox = text.getBoundingClientRect();
        const box = element.getBoundingClientRect();
        return Math.max(box.left - textBox.left, textBox.right - box.right);
      });
      expect(overflow, `${field} must fit its cell`).toBeLessThan(1);
    }
    // Playwright 1.65's Firefox crashes when evaluateAll reads image dimensions
    // through the chained label locator. Inspect descendants from the summary instead.
    await expect.poll(() => summary.evaluate((element) =>
      Array.from(element.querySelectorAll("img")).every((image) => image.complete && image.naturalWidth > 0),
    )).toBe(true);
    await expect(summary).toBeInViewport({ratio: 1});
    const currentETA = (await page.getByLabel("Current runway ETA").boundingBox())!;
    const currentSTA = (await page.getByLabel("Current runway STA").boundingBox())!;
    const initialSTA = (await page.getByLabel("Initial STA-FF").boundingBox())!;
    const screenshot = await page.screenshot({animations: "disabled"});
    const seamPixels = await page.evaluate(async ({base64, points}) => {
      const image = new Image();
      image.src = `data:image/png;base64,${base64}`;
      await image.decode();
      const canvas = document.createElement("canvas");
      canvas.width = image.width;
      canvas.height = image.height;
      const context = canvas.getContext("2d")!;
      context.drawImage(image, 0, 0);
      return points.map(([x, y]) => [...context.getImageData(Math.floor(x), Math.floor(y), 1, 1).data].slice(0, 3));
    }, {base64: screenshot.toString("base64"), points: [
      [currentSTA.x + 5, currentSTA.y],
      [initialSTA.x + 5, initialSTA.y],
      [currentETA.x, currentETA.y + 3],
    ]});
    // Undivided fields share a continuous cream surface, even where their
    // CSS grid edges fall between device pixels. Dark seams are not dividers.
    expect(seamPixels).toEqual([[239, 241, 233], [239, 241, 233], [239, 241, 233]]);
    await summary.screenshot({path: testInfo.outputPath(`flight-information-${width}.png`), animations: "disabled"});
    await testInfo.attach(`Flight information at ${width}px`, {path: testInfo.outputPath(`flight-information-${width}.png`), contentType: "image/png"});
    expect(errors).toEqual([]);
  });
}

test("refreshes EAT from HTTP detail and clears it without substituting another clock", async ({page}, testInfo) => {
  const response = structuredClone(flightInformationDetail);
  await page.route(detailURL, (route) => route.fulfill({json: response}));
  await page.goto("/visual-tests/flight-information-preview.html?api");
  const eat = page.getByLabel("Holding EAT", {exact: true});
  await expect(eat).toHaveText("21:31:30");

  response.holding_plan!.approach_release_time = "2026-10-21T01:34:45+02:00";
  await page.evaluate(() => window.dispatchEvent(new Event("aman-preview-refresh")));
  await expect(eat).toHaveText("23:34:45");
  response.holding_plan = null;
  await page.evaluate(() => window.dispatchEvent(new Event("aman-preview-refresh")));
  await expect(eat).toBeEmpty();
  await expect(page.getByLabel("Expected holding duration")).toBeEmpty();
  await expect(page.getByLabel("Holding information")).not.toContainText("UTC");
  await expect(page.getByLabel("Holding fix", {exact: true})).toHaveText("ROSBI");
  await page.getByLabel("Flight information summary").screenshot({path: testInfo.outputPath("flight-information-no-eat.png"), animations: "disabled"});
});

test("draws the estimated route and gives the next waypoint label priority", async ({page}) => {
  const response = {
    ...flightInformationDetail,
    flight: {...flightInformationDetail.flight, wake_category: "L", direct_to: null},
    position: {latitude: 54.9, longitude: 12, altitude_feet: 20000, groundspeed_knots: 199, track_true_degrees: 48, observed_at: "2026-10-20T21:00:00Z"},
    calculation: null,
    teta_basis: {...flightInformationDetail.teta_basis!, prediction_basis: "reta"},
    route_estimate: {
      distance_to_go_nm: 44.6,
      legs: [
        {id: "next", from: "CURRENT_POSITION", to: "OLPIB", start_latitude: 54.9, start_longitude: 12, end_latitude: 55.2, end_longitude: 12.5},
        {id: "nearby", from: "OLPIB", to: "CH626", start_latitude: 55.2, start_longitude: 12.5, end_latitude: 55.195, end_longitude: 12.508},
      ],
    },
    filed_route_geometry: {
      reasons: [],
      legs: [{id: "filed", from: "EDDH", to: "EKCH", start_latitude: 53.63, start_longitude: 9.99, end_latitude: 55.62, end_longitude: 12.65}],
    },
  };
  await page.route(detailURL, (route) => route.fulfill({json: response}));
  await page.goto("/visual-tests/flight-information-preview.html?api");
  await expect(page.getByLabel("Route via OLPIB")).toHaveText("ROUTE45nmOLPIB");
  await page.getByRole("button", {name: "Technical evidence"}).click();
  const map = page.getByTestId("aman-route-map");
  await expect(map.locator('path[stroke="#f3d02e"]')).toBeVisible();
  await expect(map.locator('path[stroke="#0891b2"]')).toBeVisible();
  await expect(map.locator('path[stroke-dasharray="7 9"]')).toBeAttached();
  await expect(map.getByText("OLPIB", {exact: true})).toBeInViewport();
  await expect(map.getByText("CH626", {exact: true})).toHaveCount(0);
});

test("opens real technical evidence and supports keyboard closing and reopening", async ({page}) => {
  await page.route(detailURL, (route) => route.fulfill({json: flightInformationDetail}));
  await page.goto("/visual-tests/flight-information-preview.html?api");
  const close = page.getByRole("button", {name: "Close flight detail"});
  await expect(page.getByLabel("Holding EAT", {exact: true})).toHaveText("21:31:30");
  await expect(page.getByRole("dialog")).toBeFocused();
  await expect(close).toHaveCSS("outline-style", "none");
  await expect(close).toHaveCSS("text-decoration-line", "none");
  await page.keyboard.press("Tab");
  await expect(page.getByLabel("STAR waypoint estimates")).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.getByRole("button", {name: "Technical evidence"})).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(close).toBeFocused();
  await expect(close).toHaveCSS("text-decoration-line", "underline");
  const technical = page.getByRole("button", {name: "Technical evidence"});
  await technical.click();
  await expect(technical).toHaveAttribute("aria-expanded", "true");
  await expect(page.getByRole("heading", {name: "Expected holding & approach release"})).toBeVisible();
  await expect(page.getByLabel("Holding EAT", {exact: true})).toBeVisible();
  await technical.click();
  await expect(technical).toHaveAttribute("aria-expanded", "false");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.getByRole("button", {name: "Open flight information"}).click();
  await expect(page.getByLabel("Holding EAT", {exact: true})).toHaveText("21:31:30");
  await close.click();
  await expect(page.getByRole("button", {name: "Open flight information"})).toBeFocused();
});
