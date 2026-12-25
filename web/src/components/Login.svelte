<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app, onLoggedIn } from '../lib/store.svelte';
  import { navigate } from '../lib/router.svelte';
  import { signInError } from '../lib/signin';
  import Logo from './Logo.svelte';
  let username = $state(''), password = $state(''), busy = $state(false), err = $state('');
  async function submit(e: Event) {
    e.preventDefault(); busy = true; err = '';
    try { onLoggedIn(await api.login(username.trim(), password)); navigate('/'); }
    catch (x) {
      const code = x instanceof ApiError ? x.code : '';
      // The first run started again: App shows its page.
      if (code === 'first_run') { try { app.firstRun = (await api.setupNeeded(8000)).firstRun ?? null; } catch { /* the error below stays */ } }
      err = signInError(code, x instanceof Error ? x.message : String(x), app.linuxLogin);
    }
    finally { busy = false; }
  }
</script>
<main class="mx-auto flex min-h-dvh max-w-sm flex-col justify-center px-4">
  <div class="mb-6 flex items-center gap-2"><Logo size={28} /><h1 class="text-2xl font-bold tracking-tight">nodespot</h1></div>
  <form class="card space-y-4 p-5" onsubmit={submit}>
    <h2 class="text-lg font-semibold">Sign in</h2>
    {#if app.nobody}
      <div class="space-y-1 rounded border border-warn bg-warn/10 p-3 text-sm" role="alert">
        <p class="font-medium">Nobody can sign in yet.</p>
        <p>This computer has no Linux user with a password who may use sudo. On a Raspberry Pi card, write the card again and set a user name and password in Raspberry Pi Imager. On any other computer, run <code class="font-mono">sudo nodespot admin list</code> to see what to do, then reload this page.</p>
      </div>
    {:else if app.linuxLogin}
      <p class="text-sm text-muted">Use your Linux user name and password for this computer, not root.{#if app.setupNeeded}{' '}On a card made with Raspberry Pi Imager, they are the ones you chose there.{/if}</p>
    {/if}
    <div><label class="label" for="u">Username</label><input id="u" class="input" bind:value={username} autocomplete="username" autocapitalize="none" spellcheck="false" required /></div>
    <div><label class="label" for="p">Password</label><input id="p" class="input" type="password" bind:value={password} autocomplete="current-password" required /></div>
    {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
    <button class="btn btn-primary w-full" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button>
  </form>
</main>
