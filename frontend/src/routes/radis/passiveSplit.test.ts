import {describe, expect, it} from "vitest";
import {passiveSplit} from "./passiveSplit";

const layout = {total: 1000, base: 300, min: 50, slack: 0};

describe("passiveSplit", () => {
  it("keeps the default split while both sections fit", () => {
    expect(passiveSplit({...layout, top: 200, bottom: 100})).toBe(300);
  });

  it("keeps the default split while both sections overflow", () => {
    expect(passiveSplit({...layout, top: 900, bottom: 600})).toBe(300);
  });

  it("grows PASSIVE_BOTTOM into free space in PASSIVE_TOP", () => {
    expect(passiveSplit({...layout, top: 200, bottom: 450})).toBe(450);
  });

  it("grows PASSIVE_BOTTOM only as far as PASSIVE_TOP's strips allow", () => {
    expect(passiveSplit({...layout, top: 400, bottom: 900})).toBe(600);
  });

  it("grows PASSIVE_TOP into free space in PASSIVE_BOTTOM", () => {
    expect(passiveSplit({...layout, top: 780, bottom: 100})).toBe(220);
  });

  it("grows PASSIVE_TOP only as far as PASSIVE_BOTTOM's strips allow", () => {
    expect(passiveSplit({...layout, top: 2000, bottom: 150})).toBe(150);
  });

  it("leaves an empty section room for a drop", () => {
    expect(passiveSplit({...layout, top: 2000, bottom: 4})).toBe(50);
    expect(passiveSplit({...layout, top: 4, bottom: 2000})).toBe(950);
  });

  it("keeps the default inside the minimums on a short board", () => {
    expect(passiveSplit({total: 80, base: 79, min: 50, slack: 0, top: 4, bottom: 4})).toBe(40);
  });

  it("keeps the default when a section exactly fills its share", () => {
    expect(passiveSplit({...layout, top: 700, bottom: 300})).toBe(300);
  });

  it("leaves a spare strip slot in the section that gives up space", () => {
    expect(passiveSplit({...layout, slack: 90, top: 200, bottom: 900})).toBe(710);
    expect(passiveSplit({...layout, slack: 90, top: 2000, bottom: 150})).toBe(240);
  });

  it("grows a section to its strips and a spare strip slot", () => {
    expect(passiveSplit({...layout, slack: 90, top: 200, bottom: 400})).toBe(490);
    expect(passiveSplit({...layout, slack: 90, top: 650, bottom: 50})).toBe(260);
  });

  it("grows an exactly full section when the other has room", () => {
    expect(passiveSplit({...layout, slack: 90, top: 200, bottom: 300})).toBe(390);
  });

  it("does not take space a section needs for its spare slot", () => {
    expect(passiveSplit({...layout, slack: 90, top: 650, bottom: 400})).toBe(300);
    expect(passiveSplit({...layout, slack: 90, top: 800, bottom: 250})).toBe(300);
  });
});
