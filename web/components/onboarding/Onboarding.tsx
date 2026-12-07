"use client";

import Link from "next/link";
import { useEffect, useId, useState } from "react";
import { ApiError, getAccount, openSession, type Account, type Session } from "@/lib/api";
import { formatCents } from "@/lib/money";
import { accountNameProblem, clearSession, loadSession, passwordProblem, saveSession } from "@/lib/session";

type State =
  | { step: "checking" }
  | { step: "form"; error?: string }
  | { step: "submitting" }
  | {
      step: "welcome";
      session: Session;
      account?: Account;
      accountError?: string;
    };

function explain(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 0 || e.status >= 500)
      return "The exchange server isn't reachable right now. Please try again in a minute.";
    if (e.status === 401) return "Wrong account name or password.";
    return e.message.charAt(0).toUpperCase() + e.message.slice(1) + (/[.!?]$/.test(e.message) ? "" : ".");
  }
  return "Something went wrong. Please try again.";
}

/**
 * Opens a paper-money account (POST /api/v1/session with create) or signs in to an existing one
 * with its password, and shows the paper account.
 */
export function Onboarding() {
  const [state, setState] = useState<State>({ step: "checking" });
  const [mode, setMode] = useState<"create" | "signin">("create");
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [agreed, setAgreed] = useState(false);
  const [touched, setTouched] = useState(false);
  const ids = {
    name: useId(),
    hint: useId(),
    err: useId(),
    agree: useId(),
    pw: useId(),
    pwHint: useId(),
    pwErr: useId(),
  };

  const showAccount = async (session: Session) => {
    setState({ step: "welcome", session });
    try {
      const account = await getAccount(session.token);
      setState({ step: "welcome", session, account });
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        clearSession();
        setState({
          step: "form",
          error: "Your session has ended. Open it again below.",
        });
        return;
      }
      setState({ step: "welcome", session, accountError: explain(e) });
    }
  };

  useEffect(() => {
    const s = loadSession();
    if (s) void showAccount(s);
    else setState({ step: "form" });
  }, []);

  const creating = mode === "create";
  const problem = accountNameProblem(name);
  const pwProblem = creating ? passwordProblem(name, password) : password ? null : "Enter your password.";
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (problem || pwProblem || (creating && !agreed)) return;
    setState({ step: "submitting" });
    try {
      const session = await openSession(name, password, creating);
      setPassword("");
      saveSession(session);
      await showAccount(session);
    } catch (err) {
      setState({ step: "form", error: explain(err) });
    }
  };

  if (state.step === "checking") {
    return (
      <p className="text-muted" aria-busy="true">
        Checking for an open session…
      </p>
    );
  }

  if (state.step === "welcome") {
    const a = state.account;
    const figures: [string, number | undefined][] = [
      ["Paper cash", a?.cashCents],
      ["Equity", a?.equityCents],
      ["Available for new orders", a?.availableCents],
    ];
    return (
      <section
        aria-labelledby="welcome"
        className="rounded-xl border border-line bg-surface p-5 sm:p-6"
        data-testid="welcome"
      >
        <h2 id="welcome" className="text-xl font-semibold">
          Welcome, <span className="font-mono">{state.session.account}</span>
        </h2>
        <p className="mt-1 text-sm text-muted">Your paper-money account is open. Nothing here is real money.</p>
        {state.accountError ? (
          <p role="alert" className="mt-4 rounded-lg border border-line bg-raised px-4 py-3 text-sm">
            {state.accountError}
          </p>
        ) : (
          <dl className="mt-5 grid gap-3 sm:grid-cols-3" aria-busy={!a}>
            {figures.map(([label, v]) => (
              <div key={label} className="rounded-lg border border-line bg-raised p-4">
                <dt className="text-xs text-muted">{label}</dt>
                <dd className="tabular mt-1 font-mono text-lg font-semibold">
                  {v === undefined ? "…" : formatCents(v)}
                </dd>
              </div>
            ))}
          </dl>
        )}
        <div className="mt-6 flex flex-wrap gap-3">
          <Link
            href="/trade/"
            className="rounded-md bg-brand px-4 py-2 text-sm font-semibold text-brand-fg hover:opacity-90"
          >
            Start trading
          </Link>
          <Link href="/markets/" className="rounded-md border border-line px-4 py-2 text-sm font-medium hover:bg-raised">
            Browse contracts
          </Link>
          <button
            type="button"
            onClick={() => {
              clearSession();
              setName("");
              setPassword("");
              setMode("signin");
              setAgreed(false);
              setTouched(false);
              setState({ step: "form" });
            }}
            className="rounded-md border border-line px-4 py-2 text-sm font-medium hover:bg-raised"
          >
            Sign out
          </button>
        </div>
        <p className="mt-4 text-xs text-muted">
          The session lasts 12 hours on this device.
        </p>
      </section>
    );
  }

  const busy = state.step === "submitting";
  const nameError = touched && problem;
  const pwError = touched && pwProblem;
  const switchTo = (m: "create" | "signin") => {
    setMode(m);
    setTouched(false);
    if (state.step === "form" && state.error) setState({ step: "form" });
  };
  return (
    <form
      onSubmit={submit}
      noValidate
      className="space-y-5 rounded-xl border border-line bg-surface p-5 sm:p-6"
      data-testid="onboarding-form"
    >
      <div role="group" aria-label="Account" className="inline-flex rounded-lg border border-line p-1">
        {(
          [
            ["create", "New account"],
            ["signin", "Sign in"],
          ] as const
        ).map(([m, label]) => (
          <button
            key={m}
            type="button"
            aria-pressed={mode === m}
            onClick={() => switchTo(m)}
            className="rounded-md px-3 py-1.5 text-sm font-medium aria-pressed:bg-raised aria-pressed:text-fg text-muted hover:text-fg"
          >
            {label}
          </button>
        ))}
      </div>
      <div>
        <label htmlFor={ids.name} className="block text-sm font-medium">
          Account name
        </label>
        <input
          id={ids.name}
          name="username"
          value={name}
          onChange={(e) => setName(e.target.value.toLowerCase())}
          onBlur={() => setTouched(true)}
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={32}
          aria-invalid={nameError ? true : undefined}
          aria-describedby={`${ids.hint}${nameError ? ` ${ids.err}` : ""}`}
          className="mt-1 w-full rounded-md border border-line bg-bg px-3 py-2 font-mono text-fg aria-[invalid=true]:border-down"
          placeholder="e.g. green-valley-farm"
        />
        <p id={ids.hint} className="mt-1 text-xs text-muted">
          3–32 lowercase letters, digits, “-” or “_”. Other traders never see it.
        </p>
        {nameError && (
          <p id={ids.err} className="mt-1 text-sm text-down">
            {problem}
          </p>
        )}
      </div>
      <div>
        <label htmlFor={ids.pw} className="block text-sm font-medium">
          Password
        </label>
        <input
          id={ids.pw}
          name="password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          onBlur={() => setTouched(true)}
          autoComplete={creating ? "new-password" : "current-password"}
          maxLength={256}
          aria-invalid={pwError ? true : undefined}
          aria-describedby={`${ids.pwHint}${pwError ? ` ${ids.pwErr}` : ""}`}
          className="mt-1 w-full rounded-md border border-line bg-bg px-3 py-2 text-fg aria-[invalid=true]:border-down"
        />
        <p id={ids.pwHint} className="mt-1 text-xs text-muted">
          {creating
            ? "At least 10 characters, not containing the account name. A short sentence works well."
            : "The password you chose when you opened the account."}
        </p>
        {pwError && (
          <p id={ids.pwErr} className="mt-1 text-sm text-down">
            {pwProblem}
          </p>
        )}
      </div>
      {creating && (
        <div className="flex items-start gap-3">
          <input
            id={ids.agree}
            type="checkbox"
            checked={agreed}
            onChange={(e) => setAgreed(e.target.checked)}
            className="mt-1 h-4 w-4 shrink-0 accent-[rgb(var(--brand))]"
          />
          <label htmlFor={ids.agree} className="text-sm">
            I understand FarmExc is a simulated market: the $1,000,000 is paper money that cannot be deposited,
            withdrawn or paid out, and prices are not real market quotes.
          </label>
        </div>
      )}
      {creating && (
        <p className="text-xs text-muted">
          Your data stays yours: nothing about you is shared unless you choose to.{" "}
          <Link href="/data/" className="text-fg underline underline-offset-2 hover:no-underline">
            How we treat your data
          </Link>
        </p>
      )}
      {creating && touched && !agreed && (
        <p className="text-sm text-down">Please confirm you understand this is a simulation.</p>
      )}
      {state.step === "form" && state.error && (
        <p
          role="alert"
          className="rounded-lg border border-line bg-raised px-4 py-3 text-sm"
          data-testid="onboarding-error"
        >
          {state.error}
        </p>
      )}
      <button
        type="submit"
        disabled={busy}
        className="rounded-md bg-brand px-5 py-2.5 text-sm font-semibold text-brand-fg hover:opacity-90 disabled:opacity-60"
      >
        {busy ? (creating ? "Opening…" : "Signing in…") : creating ? "Open paper account" : "Sign in"}
      </button>
    </form>
  );
}
