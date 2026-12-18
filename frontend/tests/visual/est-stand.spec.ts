import { expect, test } from "@playwright/test";

test("inbound assignments appear on grey until an arrival occupies the stand", async ({ page }, testInfo) => {
  await page.goto("/visual-tests/est-preview.html");

  const assignedInbound = page.getByTestId("assigned-inbound");
  const parkedArrival = page.getByTestId("parked-arrival");
  const reservedDeparture = page.getByTestId("reserved-departure");

  await expect(assignedInbound.getByRole("button")).toHaveCSS("background-color", "rgb(217, 217, 217)");
  await expect(assignedInbound.getByRole("button")).toContainText("SAS401");
  await expect(assignedInbound).not.toContainText(/CONFIRMED|AUTOMATIC|ETA|EXP/);

  const parkedStand = parkedArrival.getByRole("button");
  await expect(parkedStand).toHaveCSS("background-color", "rgb(255, 242, 142)");
  await expect(parkedStand).toContainText("A19");
  await expect(parkedStand).toContainText("NAX782");
  await expect(parkedStand).toContainText("A320");
  await expect(parkedStand).not.toContainText("22L");

  await expect(reservedDeparture.getByRole("button", { name: "A20" })).toHaveCSS("background-color", "rgb(217, 217, 217)");
  await expect(reservedDeparture).not.toContainText("SAS900");
  await expect(reservedDeparture).not.toContainText(/RESERVED|AUTOMATIC|EXP/);

  await testInfo.attach("est-arrival-visibility", {
    body: await page.getByTestId("est-arrival-visual").screenshot(),
    contentType: "image/png",
  });
});

test("only active PDC validations flash the whole stand", async ({ page }, testInfo) => {
  await page.goto("/visual-tests/est-preview.html");
  const board = page.getByTestId("est-pdc-visual");
  const showAt = (ms: number) => page.evaluate((time) => {
    for (const animation of document.getAnimations()) {
      animation.pause();
      animation.currentTime = time;
    }
  }, ms);
  const stand = (callsign: string) => board.getByRole("button", { name: callsign });

  for (const [name, ms, invalid, ready, text] of [
    ["flash", 250, "rgb(242, 242, 242)", "rgb(242, 242, 242)", "rgb(0, 0, 0)"],
    ["normal", 750, "rgb(149, 149, 149)", "rgb(19, 19, 118)", "rgb(255, 255, 255)"],
  ] as const) {
    await showAt(ms);
    await expect(stand("SAS502")).toHaveCSS("background-color", invalid);
    await expect(stand("SAS503")).toHaveCSS("background-color", ready);
    await expect(stand("SAS503")).toHaveCSS("color", text);
    await expect(stand("SAS501")).toHaveCSS("background-color", "rgb(149, 149, 149)");
    await expect(stand("SAS504")).toHaveCSS("background-color", "rgb(149, 149, 149)");
    const path = testInfo.outputPath(`est-pdc-${name}.png`);
    await board.screenshot({ path });
    await testInfo.attach(`est-pdc-${name}`, { path, contentType: "image/png" });
  }
});
