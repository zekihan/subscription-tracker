import type React from "react";
import { getStore, newOp } from "../data/index.ts";
import { RetrySheet } from "./RetrySheet.tsx";
import { sentence, useApp } from "./shared.tsx";

/** A change that needs no form. A lost answer is asked for again with the same request. */
export function Quick({ type, input, label, done, closes = false, className = "btn plain small" }: {
  type: string;
  input: object;
  label: string;
  done: string;
  closes?: boolean;
  className?: string;
}): React.JSX.Element {
  const { editable, open, close } = useApp();
  return (
    <button type="button" className={className} disabled={!editable} onClick={() => {
      const op = newOp(type, input);
      const store = getStore();
      if (closes) close();
      store.change(op).then(response => {
        if (response.ok) store.pushToast(done, response.result?.change_id ?? undefined);
        else store.pushToast(sentence(response.error?.message ?? "It could not be saved"));
      }).catch(() => open(<RetrySheet op={op} done={done} />));
    }}>{label}</button>
  );
}
