import { useState } from "react";
import type React from "react";
import { getStore } from "../data/index.ts";
import type { Op } from "../data/index.ts";
import { Sheet, useApp } from "./shared.tsx";

/** Asks again for the answer to a change that was sent without a form. */
export function RetrySheet({ op, done }: { op: Op; done: string }): React.JSX.Element {
  const { close } = useApp();
  const [busy, setBusy] = useState(false);
  const store = getStore();

  async function retry(): Promise<void> {
    setBusy(true);
    try {
      const response = await store.change(op);
      close();
      if (response.ok) store.pushToast(done, response.result?.change_id ?? undefined);
      else store.pushToast(response.error?.message ?? "It could not be saved.");
    } catch {
      setBusy(false);
    }
  }

  return (
    <Sheet title="Not confirmed">
      <div className="sheet-body">
        <p className="error" role="alert">
          The connection was lost, so it may or may not be saved. Try again: it is never saved twice.
        </p>
      </div>
      <div className="sheet-foot">
        <div className="acts">
          <button type="button" className="btn" disabled={busy} onClick={() => void retry()}>{busy ? "Saving…" : "Try again"}</button>
        </div>
      </div>
    </Sheet>
  );
}
