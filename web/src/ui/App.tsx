import { Fragment, useState, useSyncExternalStore } from "react";
import type React from "react";
import type { ReactNode } from "react";
import { canChange, gateFor, getStore } from "../data/index.ts";
import type { Gate, StoreState } from "../data/index.ts";
import { timeText } from "../data/dates.ts";
import { newOp } from "../data/index.ts";
import { Costs } from "./Costs.tsx";
import { Detail } from "./Detail.tsx";
import { Home } from "./Home.tsx";
import { PaymentMethods } from "./MethodSheets.tsx";
import { RetrySheet } from "./RetrySheet.tsx";
import { goBack, navigate, useRoute } from "./route.ts";
import type { Route } from "./route.ts";
import { AppContext, sentence, useApp } from "./shared.tsx";
import { AddSheet, EditSheet } from "./SubscriptionSheets.tsx";
import { History, Settings } from "./Settings.tsx";

const TABS = [["home", "Home"], ["costs", "Costs"], ["settings", "Settings"]] as const;

export default function App(): React.JSX.Element {
  const store = getStore();
  const state = useSyncExternalStore(store.subscribe, store.getState);
  const gate = gateFor(state);
  if (gate) return <GateCard gate={gate} online={state.online} />;
  if (!state.snapshot) {
    return (
      <div className="gate">
        <div className="card">
          <Title />
          <p role="status">
            {!state.online ? "You are offline, and there is no copy on this device yet."
              : state.reachable ? "Loading…" : "The server can't be reached. Trying again…"}
          </p>
        </div>
      </div>
    );
  }
  return <Main state={{ ...state, snapshot: state.snapshot }} />;
}

function Title(): React.JSX.Element {
  return <h1><img src="/icon.svg" alt="" />Subscriptions</h1>;
}

function GateCard({ gate, online }: { gate: Exclude<Gate, null>; online: boolean }): React.JSX.Element {
  const store = getStore();
  return (
    <div className="gate">
      <div className="card">
        <Title />
        {gate === "sign-in" && (
          <>
            <p>Sign in to see your subscriptions.</p>
            <a className="btn" href="/auth/login">Sign in</a>
          </>
        )}
        {gate === "logout-pending" && (
          <>
            <p data-testid="logout-pending" role="status">
              Sign-out is not finished. Your session is still active on the server until it reaches us
              {online ? "." : ", which happens when you are back online."}
            </p>
            <button type="button" className="btn" onClick={() => void store.finishLogout()}>Retry sign-out</button>
          </>
        )}
        {gate === "check-failed" && (
          <>
            <p data-testid="check-failed" role="status">Could not check whether sign-out is pending, so nothing is loaded yet.</p>
            <button type="button" className="btn" onClick={() => void store.recheck()}>Try again</button>
          </>
        )}
      </div>
    </div>
  );
}

type Loaded = StoreState & { snapshot: NonNullable<StoreState["snapshot"]> };

function Main({ state }: { state: Loaded }): React.JSX.Element {
  const route = useRoute();
  const [tag, setTag] = useState("");
  const [sheet, setSheet] = useState<{ content: ReactNode; key: number } | null>(null);
  const editable = canChange(state);
  const { snapshot } = state;
  // A tag that no subscription uses any more filters nothing.
  const activeTag = snapshot.subscriptions.some(sub => sub.tags.includes(tag)) ? tag : "";
  const app = {
    snapshot, state, editable,
    open: (content: ReactNode) => setSheet(previous => ({ content, key: (previous?.key ?? 0) + 1 })),
    close: () => setSheet(null),
  };
  const sub = route.page === "subscription" ? snapshot.subscriptions.find(({ id }) => id === route.id) : undefined;

  return (
    <AppContext.Provider value={app}>
      <Header route={route} name={sub?.name} />
      <main className="shell in">
        {TABS.some(([page]) => page === route.page) && (
          <nav className="tabs" aria-label="Screens">
            {TABS.map(([page, label]) => (
              <button key={page} type="button" aria-current={route.page === page ? "page" : undefined} onClick={() => navigate({ page })}>{label}</button>
            ))}
          </nav>
        )}
        {!editable && (
          <p className="banner" role="status" data-testid="offline">
            <span>{state.online ? "The server can't be reached." : "You are offline."} This is from {timeText(snapshot.generated_at, snapshot.time_zone, snapshot.today)}.</span>
            {state.online && <button type="button" className="link" onClick={() => void getStore().refresh()}>Try again</button>}
          </p>
        )}
        {route.page === "home" && <Home tag={activeTag} setTag={setTag} />}
        {route.page === "costs" && <Costs tag={activeTag} setTag={setTag} />}
        {route.page === "settings" && <Settings />}
        {route.page === "payment-methods" && <PaymentMethods />}
        {route.page === "history" && <History key={route.subscriptionId} subscriptionId={route.subscriptionId} />}
        {route.page === "subscription" && (sub ? <Detail key={sub.id} sub={sub} /> : <p className="card empty">This subscription isn't there any more.</p>)}
      </main>
      {sheet && <Fragment key={sheet.key}>{sheet.content}</Fragment>}
      <Toasts />
    </AppContext.Provider>
  );
}

function Header({ route, name }: { route: Route; name?: string }): React.JSX.Element {
  const { open, editable, snapshot } = useApp();
  const inner = route.page === "subscription" || route.page === "history" || route.page === "payment-methods";
  const title = {
    home: "Subscriptions", costs: "Costs", settings: "Settings", "payment-methods": "Payment methods", history: "History", subscription: name ?? "Subscription",
  }[route.page];
  const sub = route.page === "subscription" ? snapshot.subscriptions.find(({ id }) => id === route.id) : undefined;
  return (
    <header className="top">
      <div className="shell">
        {inner ? (
          <div className="brand">
            <button type="button" className="back" aria-label="Back" onClick={() => goBack(route.page === "subscription" ? { page: "home" } : { page: "settings" })}>‹</button>
            <h1>{title}</h1>
          </div>
        ) : (
          <button type="button" className="brand" aria-label={`${title}, go to Home`} onClick={() => navigate({ page: "home" })}>
            <img src="/icon.svg" alt="" /><h1>{title}</h1>
          </button>
        )}
        {route.page === "home" && <button type="button" className="btn" disabled={!editable} onClick={() => open(<AddSheet />)}>Add</button>}
        {sub && <button type="button" className="btn plain" disabled={!editable} onClick={() => open(<EditSheet sub={sub} />)}>Edit</button>}
      </div>
    </header>
  );
}

function Toasts(): React.JSX.Element {
  const { state, open } = useApp();
  const store = getStore();

  function undo(toast: { id: string; undo?: string }): void {
    store.dismissToast(toast.id);
    const op = newOp("undo", { change_id: toast.undo });
    store.change(op).then(response => {
      store.pushToast(response.ok ? "Undone" : sentence(response.error?.message ?? "It could not be undone"));
    }).catch(() => open(<RetrySheet op={op} done="Undone" />));
  }

  return (
    <div className="toasts" aria-live="polite">
      {state.toasts.map(toast => (
        <div key={toast.id} className="toast">
          <span>{toast.message}</span>
          {toast.undo
            ? <button type="button" className="btn plain small" onClick={() => undo(toast)}>Undo</button>
            : <button type="button" className="btn plain small" onClick={() => store.dismissToast(toast.id)}>OK</button>}
        </div>
      ))}
    </div>
  );
}
