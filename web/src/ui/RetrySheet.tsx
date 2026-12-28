import { useState } from "react";
import type React from "react";
import { send, Sheet, useApp } from "./shared.tsx";
import type { Step } from "./shared.tsx";

/** Asks again for the answer to a change that was sent without a form, and goes on from there. */
export function RetrySheet({ step }: { step: Step }): React.JSX.Element {
  const { close } = useApp();
  const [current, setCurrent] = useState(step);
  const [busy, setBusy] = useState(false);

  async function retry(): Promise<void> {
    setBusy(true);
    const left = await send(current);
    if (!left) {
      close();
      return;
    }
    setCurrent(left);
    setBusy(false);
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
