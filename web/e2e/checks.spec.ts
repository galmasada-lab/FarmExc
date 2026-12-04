import { expect, test } from "@playwright/test";
import { axeViolations, layoutProblems } from "./checks";

// The layout and accessibility checks must catch what they claim to; each case is a known defect.
test.describe("checker self-test", () => {
  test.beforeEach(async ({ page }) => page.setViewportSize({ width: 375, height: 700 }));

  test("clean markup passes", async ({ page }) => {
    await page.setContent(`<html lang="en"><head><title>ok</title></head><body><main><h1>Fine</h1><a href="#">Link</a></main></body></html>`);
    expect(await layoutProblems(page)).toEqual([]);
  });

  test("horizontal overflow", async ({ page }) => {
    await page.setContent(`<body><div style="width:600px;height:10px"></div></body>`);
    const p = await layoutProblems(page);
    expect(p.some((x) => x.startsWith("page scrolls horizontally"))).toBe(true);
    expect(p.some((x) => x.startsWith("sticks out of the viewport"))).toBe(true);
  });

  test("content may scroll inside a scroller that fits, but the scroller may not stick out", async ({ page }) => {
    await page.setContent(`<body style="margin:0"><div style="overflow-x:auto;width:300px"><div style="width:900px">wide table</div></div></body>`);
    expect(await layoutProblems(page)).toEqual([]);
    await page.setContent(`<body style="margin:0"><div style="overflow-x:auto;width:500px"><div style="width:900px">wide table</div></div></body>`);
    expect((await layoutProblems(page)).some((x) => x.startsWith("sticks out of the viewport"))).toBe(true);
  });

  test("a sticky header may cover scrolled content, but not overlap itself", async ({ page }) => {
    const html = (inner: string) =>
      `<body style="margin:0"><header style="position:sticky;top:0;height:40px;background:#fff"><a href="#">Logo</a>${inner}</header><div style="height:2000px"><button style="margin-top:10px">Under</button></div></body>`;
    await page.setContent(html(""));
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.evaluate(() => window.scrollBy(0, 30));
    expect(await layoutProblems(page)).toEqual([]);
    await page.setContent(html(`<button style="position:absolute;left:5px;top:2px">Clash</button>`));
    expect((await layoutProblems(page)).some((x) => x.startsWith("overlap"))).toBe(true);
  });

  test("clipped text", async ({ page }) => {
    await page.setContent(`<body><p style="width:60px;white-space:nowrap;overflow:hidden">A long label that is cut off</p></body>`);
    expect((await layoutProblems(page)).some((x) => x.startsWith("text clipped"))).toBe(true);
  });

  test("ellipsis is deliberate, not clipping", async ({ page }) => {
    await page.setContent(`<body><p style="width:60px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">A long label</p></body>`);
    expect(await layoutProblems(page)).toEqual([]);
  });

  test("overlapping controls", async ({ page }) => {
    await page.setContent(`<body><button style="position:absolute;top:10px;left:10px;width:100px">One</button><a href="#" style="position:absolute;top:15px;left:40px">Two</a></body>`);
    expect((await layoutProblems(page)).some((x) => x.startsWith("overlap"))).toBe(true);
  });

  test("closed disclosure content is ignored, open content is checked", async ({ page }) => {
    const html = (open: string) =>
      `<body><details ${open}><summary>Menu</summary><a href="#" style="position:absolute;top:8px;left:8px">Hidden</a></details><h1 style="margin:0">Title</h1></body>`;
    await page.setContent(html(""));
    expect(await layoutProblems(page)).toEqual([]);
    await page.setContent(html("open"));
    expect((await layoutProblems(page)).some((x) => x.startsWith("overlap"))).toBe(true);
  });

  test("axe reports low contrast and missing names", async ({ page }) => {
    await page.setContent(`<html lang="en"><head><title>t</title></head><body><main><h1>t</h1><p style="color:#777;background:#888">Low contrast text</p><button></button></main></body></html>`);
    const v = await axeViolations(page);
    expect(v.some((x) => x.startsWith("color-contrast"))).toBe(true);
    expect(v.some((x) => x.startsWith("button-name"))).toBe(true);
  });
});
