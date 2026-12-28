import type React from "react";
import { newOp, seenIn } from "../data/index.ts";
import { RetrySheet } from "./RetrySheet.tsx";
import { send, useApp } from "./shared.tsx";
import type { Step } from "./shared.tsx";
import type { Snapshot } from "../types.ts";

/** A change that needs no form. A lost answer is asked for again with the same request. */
export function Quick({ type, input, seen, basis, label, done, next, closes = false, className = "btn plain small" }: {
  type: string;
  input: object;
  /** The subscription or payment methods that the change is about. */
  seen: string[];
  /** What the owner sees, in a sheet that shows what was there when it opened. */
  basis?: Snapshot;
  label: string;
  done: string;
  /** The change to go on with when this one was not enough. */
  next?: Step["next"];
  closes?: boolean;
  className?: string;
}): React.JSX.Element {
  const { snapshot, editable, open, close } = useApp();

  async function run(): Promise<void> {
    if (closes) close();
    const revs = seenIn(basis ?? snapshot, seen);
    const left = await send({ op: newOp(type, input, revs), done, seen: revs, next });
    if (left) open(<RetrySheet step={left} />);
  }

  return <button type="button" className={className} disabled={!editable} onClick={() => void run()}>{label}</button>;
}
