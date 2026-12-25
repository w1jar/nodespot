<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app, onLoggedIn } from '../lib/store.svelte';
  import { navigate, router } from '../lib/router.svelte';
  import RestoreFlow from './RestoreFlow.svelte';
  import Logo from './Logo.svelte';
  // A setup link looks like #/setup?code=XXXX; prefill (and hide) the code.
  const linkCode = new URLSearchParams(router.query).get('code')?.trim() ?? '';
  let code = $state(linkCode), showCode = $state(!linkCode), username = $state('admin'), password = $state(''), confirm = $state(''), busy = $state(false), err = $state(''), choice = $state<'create' | 'restore'>('create');
  // An image install: the Imager user name and password get the setup code (piCode), unless a code is used instead.
  let useCode = $state(!!linkCode), piCode = $state(''), piUser = $state(''), piPassword = $state(''), shortPassword = $state(false), autoCreate = $state(false);
  const viaPi = $derived(app.systemLogin && !useCode);
  const setupCode = $derived(viaPi ? piCode : code.trim());
  const PI_ERR: Record<string, string> = {
    bad_credentials: 'Wrong user name or password.',
    rate_limited: 'Too many tries. Wait a few minutes, then try again.',
    helper_unavailable: 'The node cannot check the password right now. Try again in a moment, or use a setup code.',
    not_available: 'This node cannot sign you in this way. Use a setup code.',
  };
  async function createAccount(name: string, pass: string) {
    try {
      await api.setup(setupCode, name, pass);
      app.setupNeeded = false;
      onLoggedIn(await api.session()); navigate('/');
    } catch (x) {
      if (x instanceof ApiError && x.code === 'setup_done') { app.setupNeeded = false; navigate('/login'); return; }
      if (x instanceof ApiError && x.code === 'bad_setup_code') { showCode = true; piCode = ''; }
      err = x instanceof Error ? x.message : String(x);
    }
  }
  async function submit(e: Event) {
    e.preventDefault(); err = '';
    if (password.length < 8) { err = 'Password must be at least 8 characters.'; return; }
    if (password !== confirm) { err = 'Passwords do not match.'; return; }
    busy = true;
    await createAccount(username.trim(), password);
    busy = false;
  }
  async function piSignIn(e: Event) {
    e.preventDefault(); err = ''; busy = true;
    const name = piUser.trim(), pass = piPassword;
    try {
      const r = await api.systemLogin(name, pass);
      shortPassword = pass.length < 8;
      // The sign-in form stays up while the account is made, so the "Create account" form does not flash by.
      autoCreate = choice === 'create' && !shortPassword;
      piCode = r.code; username = name;
      if (autoCreate) await createAccount(name, pass);
      piPassword = '';
    } catch (x) {
      const c = x instanceof ApiError ? x.code : '';
      if (c === 'setup_done') { app.setupNeeded = false; navigate('/login'); return; }
      // The first run started again: App shows its page.
      if (c === 'first_run') { try { app.firstRun = (await api.setupNeeded(8000)).firstRun ?? null; } catch { /* the error below stays */ } }
      err = PI_ERR[c] ?? (x instanceof Error ? x.message : String(x));
    }
    finally { busy = false; autoCreate = false; }
  }
  function swap(toCode: boolean) { useCode = toCode; err = ''; }
</script>
<main class="mx-auto flex min-h-dvh {choice === 'restore' ? 'max-w-2xl' : 'max-w-sm'} flex-col justify-center px-4 py-8">
  <div class="mb-6 flex items-center gap-2"><Logo size={28} /><h1 class="text-2xl font-bold tracking-tight">nodespot setup</h1></div>
  <div class="mb-3 grid grid-cols-2 gap-1 rounded-md border border-line bg-surface-2/40 p-1" role="tablist" aria-label="Setup choice">
    <button type="button" role="tab" aria-selected={choice === 'create'} class="btn {choice === 'create' ? 'btn-primary' : 'border-transparent bg-transparent'}" onclick={() => (choice = 'create')}>Create account</button>
    <button type="button" role="tab" aria-selected={choice === 'restore'} class="btn {choice === 'restore' ? 'btn-primary' : 'border-transparent bg-transparent'}" onclick={() => (choice = 'restore')}>Restore from a backup</button>
  </div>
  {#if viaPi && (!piCode || autoCreate)}
  <form class="card space-y-4 p-5" onsubmit={piSignIn}>
    <p class="text-sm text-muted">{choice === 'restore' ? 'To restore a backup, sign in first.' : 'Sign in to set up this node.'} Use the user name and password you chose in Raspberry Pi Imager.</p>
    <div><label class="label" for="pu">User name</label><input id="pu" class="input" bind:value={piUser} autocomplete="username" autocapitalize="none" spellcheck="false" required /></div>
    <div><label class="label" for="pp">Password</label><input id="pp" class="input" type="password" bind:value={piPassword} autocomplete="current-password" required /></div>
    {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
    <button class="btn btn-primary w-full" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button>
    <p class="text-center text-xs text-muted"><button type="button" class="underline" onclick={() => swap(true)}>Use a setup code instead</button></p>
  </form>
  {:else if choice === 'restore' && viaPi}
  <div class="card space-y-4 p-5">
    <p class="text-sm text-muted">Setting up a replacement for an existing node? Restore its backup instead of creating a new account.</p>
    <RestoreFlow mode="setup" code={piCode} />
  </div>
  {:else if choice === 'restore'}
  <div class="card space-y-4 p-5">
    <p class="text-sm text-muted">Setting up a replacement for an existing node? Restore its backup instead of creating a new account. The setup code is required (see below).</p>
    <div><label class="label" for="rc">Setup code</label><input id="rc" class="input font-mono" bind:value={code} autocomplete="off" required /></div>
    <p class="text-xs text-muted">Show it on the server with <code class="font-mono">sudo nodespot admin setup-code</code> (also in <code class="font-mono">/var/lib/nodespot/setup-code</code>), or use the setup link the installer printed.</p>
    <RestoreFlow mode="setup" {code} />
    {#if app.systemLogin}<p class="text-center text-xs text-muted"><button type="button" class="underline" onclick={() => swap(false)}>Sign in with your Raspberry Pi Imager password instead</button></p>{/if}
  </div>
  {:else}
  <form class="card space-y-4 p-5" onsubmit={submit}>
    {#if viaPi}
    <p class="text-sm text-muted">{shortPassword ? 'nodespot needs a password of at least 8 characters. Choose one for this node.' : 'Create the account for this node.'}</p>
    {:else}
    <p class="text-sm text-muted">Create the account for this node.{#if showCode}{' '}Use the setup link the installer printed, or enter the code shown by <code class="font-mono">sudo nodespot admin setup-code</code>. You can also run <code class="font-mono">sudo nodespot admin create</code> on the server.{/if}</p>
    {/if}
    {#if !viaPi}
    {#if showCode}
      <div><label class="label" for="c">Setup code</label><input id="c" class="input font-mono" bind:value={code} autocomplete="off" required /></div>
    {:else}
      <p class="text-sm text-muted">Setup code filled in from the link. <button type="button" class="underline" onclick={() => (showCode = true)}>change</button></p>
    {/if}
    {/if}
    <div><label class="label" for="u">Username</label><input id="u" class="input" bind:value={username} autocomplete="username" required /></div>
    <div><label class="label" for="p">Password</label><input id="p" class="input" type="password" bind:value={password} autocomplete="new-password" required /></div>
    <div><label class="label" for="p2">Confirm password</label><input id="p2" class="input" type="password" bind:value={confirm} autocomplete="new-password" required /></div>
    {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
    <button class="btn btn-primary w-full" disabled={busy}>{busy ? 'Creating…' : 'Create account and sign in'}</button>
    {#if app.systemLogin && !viaPi}<p class="text-center text-xs text-muted"><button type="button" class="underline" onclick={() => swap(false)}>Sign in with your Raspberry Pi Imager password instead</button></p>{/if}
  </form>
  {/if}
</main>
