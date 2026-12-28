import type React from "react";
import { getStore, newOp } from "../data/index.ts";
import type { Op } from "../data/index.ts";
import { RetrySheet } from "./RetrySheet.tsx";
import { report, useApp } from "./shared.tsx";
import type { OpResult } from "../types.ts";

/** A change that needs no form. A lost answer is asked for again with the same request. */
export function Quick({ type, input, label, done, next, closes = false, className = "btn plain small" }: {
  type: string;
  input: object;
  label: string;
  done: string;
  /** The change to go on with when this one was not enough. */
  next?: (result: OpResult) => { type: string; input: object } | undefined;
  closes?: boolean;
  className?: string;
}): React.JSX.Element {
  const { editable, open, close } = useApp();
  return (
    <button type="button" className={className} disabled={!editable} onClick={() => {
      if (closes) close();
      const send = (op: Op): void => {
        getStore().change(op).then(response => {
          const more = response.ok && response.result ? next?.(response.result) : undefined;
          if (more) send(newOp(more.type, more.input));
          else report(response, done);
        }).catch(() => open(<RetrySheet op={op} done={done} />));
      };
      send(newOp(type, input));
    }}>{label}</button>
  );
}
