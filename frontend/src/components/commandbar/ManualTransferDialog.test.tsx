import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ManualTransferDialog } from "./ManualTransferDialog";

describe("manual transfer to approach", () => {
  const tower = { callsign: "EKCH_A_TWR", position: "118.105", identifier: "TW", section: "TWR", owned_sectors: ["TW"] };
  const west = { callsign: "EKCH_W_APP", position: "119.805", identifier: "W", section: "APP", owned_sectors: [] };
  const center = { callsign: "EKDK_UN_CTR", position: "136.555", identifier: "DK", section: "CTR", owned_sectors: [] };

  it("transfers to APP O on 118.455", () => {
    const east = { callsign: "EKCH_O_APP", position: "118.455", identifier: "O", section: "APP", owned_sectors: [] };
    const onTransfer = vi.fn();
    render(
      <ManualTransferDialog
        open
        onOpenChange={vi.fn()}
        controllers={[tower, west, center, east]}
        ownPosition={tower.position}
        ownCallsign={tower.callsign}
        onTransfer={onTransfer}
      />,
    );

    expect(screen.getByText(east.position)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "APP O" }));
    expect(onTransfer).toHaveBeenCalledExactlyOnceWith(east.position);
  });

  it("offers APP W and disables APP O when it is unstaffed", () => {
    const onTransfer = vi.fn();
    render(
      <ManualTransferDialog
        open
        onOpenChange={vi.fn()}
        controllers={[tower, west, center]}
        ownPosition={tower.position}
        ownCallsign={tower.callsign}
        onTransfer={onTransfer}
      />,
    );

    expect(screen.getByRole("button", { name: "APP O" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "APP W" }));
    expect(onTransfer).toHaveBeenCalledExactlyOnceWith(west.position);
  });
});
