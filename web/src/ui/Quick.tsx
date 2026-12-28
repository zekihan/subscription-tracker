import type React from "react";
import { newOp } from "../data/index.ts";
import { RetrySheet } from "./RetrySheet.tsx";
import { send, useApp } from "./shared.tsx";
import type { Step } from "./shared.tsx";

/** A change that needs no form. A lost answer is asked for again with the same request. */
export function Quick({ type, input, label, done, next, closes = false, className = "btn plain small" }: {
  type: string;
  input: object;
  label: string;
  done: string;
  /** The change to go on with when this one was not enough. */
  next?: Step["next"];
  closes?: boolean;
  className?: string;
}): React.JSX.Element {
  const { editable, open, close } = useApp();

  async function run(): Promise<void> {
    if (closes) close();
    const left = await send({ op: newOp(type, input), done, next });
    if (left) open(<RetrySheet step={left} />);
  }

  return <button type="button" className={className} disabled={!editable} onClick={() => void run()}>{label}</button>;
}
