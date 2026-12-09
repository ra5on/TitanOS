// How TitanOS reaches Home Assistant (1.96, owner decision of 9 Dec 2026):
// Settings › Home Assistant against isolated fixtures. Settings without the
// field show "API (Standard)"; choosing MCP stores via "mcp" and shows the
// note; "Verbindung prüfen" reports the MCP way, and a 404 at /api/mcp is
// told in words (add the integration or switch back). No text is cut.
// PLAYWRIGHT_MODULE=/abs/playwright/index.mjs UI_URL=http://127.0.0.1:5173 node scripts/test-ui-ha-via.mjs
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { fixtureFactory } from "./test-ui-fixtures.mjs";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright"
);
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.BROWSER_EXECUTABLE,
});
const base = process.env.UI_URL || "http://127.0.0.1:5173";
const out = process.env.UI_OUTPUT || "out/validation/ha-via";
await mkdir(out, { recursive: true });
const errors = [];
const create = fixtureFactory(browser, errors);

const mqtt = {
  enabled: false,
  host: "",
  port: 1883,
  username: "",
  tls: false,
  prefix: "homeassistant",
  groups: [],
  commands: [],
};

try {
  for (const [name, width] of [
    ["1440", 1440],
    ["390", 390],
  ]) {
    const { ctx, page } = await create("owner", "graphit", width);
    // Stored as 1.95 left it: no field "via".
    let settings = {
      name: "",
      enabled: true,
      url: "http://192.168.10.20:8123",
      fingerprint: "",
      account: "",
      domains: [],
      entities: [],
      policies: {},
      mqtt,
    };
    const puts = [];
    let missing = false;
    await page.route("**/api/v1/homeassistant/connections**", (r) =>
      r.fulfill({
        json: {
          connections: [
            {
              id: "main",
              name: "",
              url: settings.url,
              enabled: true,
              active: true,
              mqtt: false,
              via: settings.via,
            },
          ],
          max: 8,
        },
      }),
    );
    await page.route("**/api/v1/homeassistant/settings**", (r) => {
      const req = r.request();
      if (req.method() === "PUT") {
        const body = req.postDataJSON();
        puts.push(body);
        settings = { ...body, clearSecrets: undefined, token: undefined };
        if (settings.via !== "mcp") delete settings.via;
      }
      return r.fulfill({
        json: {
          settings,
          tokenSet: true,
          mqttPasswordSet: false,
          domains: [],
          sensorGroups: [],
          commandGroups: [],
          mqttDevices: [],
          status: { watching: true, watchError: "", mqtt: false, mqttError: "" },
          diagnostics: null,
        },
      });
    });
    await page.route("**/api/v1/homeassistant/check**", (r) => {
      if (missing)
        return r.fulfill({
          status: 502,
          json: {
            error: {
              code: "ha_mcp_missing",
              message:
                "homeassistant: server unreachable: Home Assistant has no MCP server at /api/mcp (404)",
            },
          },
        });
      return r.fulfill({
        json:
          settings.via === "mcp"
            ? { via: "mcp", server: "home-assistant", version: "2026.12.0", tools: 12 }
            : { via: "api", version: "2026.12.0", location: "Home" },
      });
    });
    await page.route("**/api/v1/homeassistant/storage**", (r) =>
      r.fulfill({
        json: {
          account: "",
          server: "",
          entries: [],
          volumes: [],
          shares: [],
          homeAssistant: true,
        },
      }),
    );
    await page.goto(base + "/settings/homeassistant");
    const row = page.locator("#connection");
    await row.waitFor();
    // Open the row of the connection.
    const way = page.getByRole("group", {
      name: "Wie soll TitanOS Home Assistant erreichen?",
    });
    if (!(await way.isVisible()))
      await row.getByRole("button").first().click();
    await way.waitFor();
    const apiChoice = way.getByRole("radio", { name: /API \(Standard\)/ });
    const mcpChoice = way.getByRole("radio", { name: /^MCP/ });
    assert.ok(await apiChoice.isChecked(), "old settings show the API");
    assert.ok(!(await mcpChoice.isChecked()));
    await way.getByText("Kyce nutzt die REST- und WebSocket-API").waitFor();
    await way.getByText("Integration „Model Context Protocol Server“").waitFor();

    await mcpChoice.check();
    await page.getByText("für Assist freigibt").waitFor();
    await page.getByRole("button", { name: "Verbindung prüfen" }).click();
    await page
      .getByText(
        "Verbunden mit dem MCP-Server von Home Assistant 2026.12.0: 12 Werkzeuge.",
      )
      .waitFor();
    assert.equal(puts.at(-1).via, "mcp", "MCP is stored");
    await row.screenshot({ path: `${out}/mcp-${name}.png`, animations: "disabled" });

    missing = true;
    await page.getByRole("button", { name: "Verbindung prüfen" }).click();
    const alert = page.locator(".notice-error[role=alert]");
    await alert
      .getByText(
        "Füge in Home Assistant die Integration „Model Context Protocol Server“ hinzu oder stelle hier auf „API (Standard)“ zurück.",
        { exact: false },
      )
      .waitFor();
    await alert.getByText("/api/mcp (404)", { exact: false }).first().waitFor();
    await row.screenshot({ path: `${out}/missing-${name}.png`, animations: "disabled" });

    // No text is cut: every line of the choice and the alert wraps.
    const clipped = await page.evaluate(() =>
      [...document.querySelectorAll("#connection fieldset *, #connection .notice-error *")]
        .filter((el) => {
          const s = getComputedStyle(el);
          return (
            s.textOverflow === "ellipsis" ||
            s.webkitLineClamp !== "none" ||
            el.scrollWidth > el.clientWidth + 1
          );
        })
        .map((el) => el.textContent),
    );
    assert.deepEqual(clipped, [], "cut text");
    if (width === 390) {
      const overflow = await page.evaluate(
        () =>
          document.documentElement.scrollWidth -
          document.documentElement.clientWidth,
      );
      assert.ok(overflow <= 0, `page scrolls sideways by ${overflow}px`);
    }

    // Back to the API: stored as "api" (titand stores nothing then).
    missing = false;
    await apiChoice.check();
    await page.getByRole("button", { name: "Verbindung prüfen" }).click();
    await page.getByText("Verbunden mit Home Assistant 2026.12.0 (Home).").waitFor();
    assert.equal(puts.at(-1).via, "api");
    await ctx.close();
  }
  assert.deepEqual(errors, []);
  console.log(`ok – screenshots in ${out}`);
} finally {
  await browser.close();
}
