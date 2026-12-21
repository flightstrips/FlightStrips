import {useState} from "react";
import type {ManagementProps} from "./AMANManagementDialog";

// Keep the response linked to its target even while another editor is open.
export function useManagementCommand(target: string | undefined, send: ManagementProps["onCommand"]) {
  const [submitted, setSubmitted] = useState<Record<string, string | null>>({});
  const onCommand: ManagementProps["onCommand"] = (intent) => {
    if (!target) return null;
    const id = send(intent);
    setSubmitted((previous) => ({...previous, [target]: id}));
    return id;
  };
  return {onCommand, command: target ? submitted[target] : undefined};
}
