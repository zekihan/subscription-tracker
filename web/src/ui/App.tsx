import { useEffect, useState } from "react";
import type React from "react";

type State = "loading" | "signed-in" | "signed-out";

export default function App(): React.JSX.Element {
  const [state, setState] = useState<State>("loading");

  useEffect(() => {
    void fetch("/auth/me", { credentials: "same-origin" })
      .then(response => setState(response.ok ? "signed-in" : "signed-out"))
      .catch(() => setState("signed-out"));
  }, []);

  async function signOut(): Promise<void> {
    await fetch("/auth/logout", { method: "POST", credentials: "same-origin" });
    setState("signed-out");
  }

  return (
    <div className="gate">
      <div className="gate-card">
        <h1>Subscriptions</h1>
        {state === "loading" && <p>Loading…</p>}
        {state === "signed-out" && (
          <>
            <p>Sign in to see your subscriptions.</p>
            <a className="button" href="/auth/login">Sign in</a>
          </>
        )}
        {state === "signed-in" && (
          <>
            <p>You are signed in. The app is still being built.</p>
            <button type="button" className="button" onClick={() => void signOut()}>Sign out</button>
          </>
        )}
      </div>
    </div>
  );
}
