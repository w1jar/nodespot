<script lang="ts">
  // The dial plan: how a radio reaches the modes, node-wide. On a DMR hat a private call to a mode's code switches the node
  // to that mode, and a group call to a number links that reflector or node. On a sound-chip radio the same codes
  // are keyed as DTMF (* then the code), and only the switch, the codes and the announcement show. On a YSF hat the
  // radio connects to the codes and numbers as Wires-X rooms.
  import { api, ApiError } from '../../lib/api';
    import { toast, toastError } from '../../lib/toast.svelte';
  import { dialHint, dialPlanBody, dialPlanDmrFields, dialPlanErrors, dialPlanForm, dialPlanTitle, dialPlanVisible, switchHint, analogDialHelp, roomHint, wiresxHelp, fieldErrors, DEFAULT_UNLINK, DEFAULT_TALK, TALK_HELP } from '../../lib/dialplan';
  import type { FieldErrors } from '../../lib/dialplan';
  import type { DialPlanInfo } from '../../lib/types';
  import { changedNames, changedPaths } from '../../lib/draft';
  import SaveBar from './SaveBar.svelte';

  let info = $state<DialPlanInfo | null>(null);
  let f = $state(dialPlanForm({ plan: {}, modeSwitch: true, announce: true, unlinkTg: DEFAULT_UNLINK, talkTg: DEFAULT_TALK, stationId: 0, dmr: false, analog: false, modes: [] }));
  let errs = $state<FieldErrors>({}), busy = $state(false);

  async function load() {
    try { const i = await api.dialPlan(); info = i; f = dialPlanForm(i); errs = {}; } catch (e) { toastError(e); }
  }
  $effect(() => { load(); });

  const show = $derived(dialPlanVisible(info));
  const dmr = $derived(dialPlanDmrFields(info));
  const analogHelp = $derived(analogDialHelp(info));
  const ysf = $derived(!!info?.ysf);
  const roomHelp = $derived(wiresxHelp(info));
  const hints = $derived(dmr || ysf); // the column with what each mode dials
  const hintFor = (mode: string, digits: number) => (ysf ? roomHint(mode, digits) : dialHint(mode, digits));

  const changed = $derived(info ? changedNames(changedPaths(dialPlanForm(info), f), [
    ['modeSwitch', 'Switch modes from the radio'],
    ['announce', 'Announce mode changes'],
    ['switchIds', 'Also allowed to switch'],
    ['unlinkTg', ysf ? 'Unlink room' : 'Unlink talkgroup'],
    ['talkTg', 'Talk-through talkgroup'],
    ...info.modes.map((r): [string, string] => [`codes.${r.mode}`, `${r.title} mode code`]),
  ]) : []);
  function discard() { if (info) { f = dialPlanForm(info); errs = {}; } }

  async function save(ev: Event) {
    ev.preventDefault();
    if (!info) return;
    errs = dialPlanErrors(f, info.modes);
    if (Object.keys(errs).length) return;
    busy = true;
    try {
      const i = await api.saveDialPlan(dialPlanBody(f, info.modes));
      info = i; f = dialPlanForm(i); toast('Dial plan saved');
    } catch (e) {
      const fe = e instanceof ApiError ? fieldErrors(e.body) : {};
      if (Object.keys(fe).length) errs = fe; else toastError(e);
    } finally { busy = false; }
  }
</script>

{#if show && info}
  <section class="card mt-4 space-y-4 p-4" aria-label={dialPlanTitle(info)} data-testid="dialplan-card">
    <h2 class="text-base font-semibold">{dialPlanTitle(info)}</h2>
    {#if analogHelp}<p class="text-xs text-muted" data-testid="dialplan-analog-help">{analogHelp}</p>{/if}
    {#if roomHelp}<p class="text-xs text-muted" data-testid="dialplan-wiresx-help">{roomHelp}</p>{/if}
    {#if dmr}<p class="text-xs text-muted">How a DMR radio talks to this node, for every mode. A private call to a mode's code switches the node to that mode. A group call to a reflector or node number links it and talks on it, and network audio comes back on that number. Only a private call to the unlink talkgroup drops the link in those modes; in BrandMeister, TGIF, Beacon and DMR+ a group or private call to it does. The same numbers work on a sound-chip radio keyed as DTMF after a *. A scheduled change always wins.</p>{/if}
    <form class="space-y-4" onsubmit={save} novalidate>
      <fieldset>
        <div class="set-rows">
        <label class="set-switch">
          <input type="checkbox" bind:checked={f.modeSwitch} data-testid="dialplan-switch" />
          <span>Switch modes from the radio<span class="block text-xs text-muted">{switchHint(info)}</span></span>
        </label>

        {#if !ysf}
        <label class="set-switch">
          <input type="checkbox" bind:checked={f.announce} data-testid="dialplan-announce" />
          <span>Announce mode changes<span class="block text-xs text-muted">The node says the new mode's name on the air after a switch from a radio ({dmr ? 'a private call' : 'DTMF'}) or by a schedule, not after Make active. A dial or unlink by DTMF says the mode's name too.</span></span>
        </label>
        {/if}

        {#if dmr || ysf}
        <div class="set-row">
          <label class="label" for="dp-ids">Also allowed to switch</label>
          <input id="dp-ids" class="input font-mono" bind:value={f.switchIds} placeholder="DMR IDs, separated by commas or spaces" autocomplete="off" spellcheck="false" inputmode="numeric"
            aria-invalid={errs.switchIds ? 'true' : undefined} aria-describedby={errs.switchIds ? 'dp-ids-err' : undefined} />
          {#if errs.switchIds}<p id="dp-ids-err" class="mt-1 text-xs text-danger" role="alert">{errs.switchIds}</p>{/if}
        </div>

        <div class="set-row">
          <label class="label" for="dp-unlink">{ysf ? 'Unlink room' : 'Unlink talkgroup'}</label>
          <input id="dp-unlink" class="input tabular-nums" bind:value={f.unlinkTg} placeholder={String(DEFAULT_UNLINK)} inputmode="numeric" autocomplete="off"
            aria-invalid={errs.unlinkTg ? 'true' : undefined} aria-describedby={errs.unlinkTg ? 'dp-unlink-err' : undefined} />
          <p class="mt-1 text-xs text-muted">{#if ysf}One for every mode. Connecting to it drops the link, as Disconnect does.{:else}One for every mode. A private call to it drops the link (in BrandMeister, TGIF, Beacon and DMR+ a group call does too).{/if}</p>
          {#if errs.unlinkTg}<p id="dp-unlink-err" class="mt-1 text-xs text-danger" role="alert">{errs.unlinkTg}</p>{/if}
        </div>

        {#if dmr}
        <div class="set-row">
          <label class="label" for="dp-talk">Talk-through talkgroup</label>
          <input id="dp-talk" class="input tabular-nums" bind:value={f.talkTg} placeholder={String(DEFAULT_TALK)} inputmode="numeric" autocomplete="off"
            aria-invalid={errs.talkTg ? 'true' : undefined} aria-describedby={errs.talkTg ? 'dp-talk-err' : 'dp-talk-help'} />
          <p id="dp-talk-help" class="mt-1 text-xs text-muted">{TALK_HELP}</p>
          {#if errs.talkTg}<p id="dp-talk-err" class="mt-1 text-xs text-danger" role="alert">{errs.talkTg}</p>{/if}
        </div>
        {/if}
        {/if}

        <div role="table" data-find="Mode codes" aria-label={hints ? 'Mode codes and dialing' : 'Mode codes'} class="space-y-2">
          <div role="row" class="hidden gap-3 text-xs font-medium text-muted sm:grid {hints ? 'grid-cols-[8rem_7rem_1fr]' : 'grid-cols-[8rem_7rem]'}">
            <span role="columnheader">Mode</span><span role="columnheader">Mode code</span>{#if hints}<span role="columnheader">Dialing</span>{/if}
          </div>
          {#each info.modes as r (r.mode)}
            <div role="row" class="grid gap-2 rounded border border-line p-2 {hints ? 'sm:grid-cols-[8rem_7rem_1fr]' : 'sm:grid-cols-[8rem_7rem]'} sm:items-start sm:gap-3 sm:border-0 sm:p-0" data-testid={'dialplan-row-' + r.mode}>
              <span role="cell" class="text-sm font-medium sm:pt-1.5">{r.title}</span>
              <div role="cell">
                <label class="label sm:sr-only" for={'dp-code-' + r.mode}>{r.title} mode code</label>
                <input id={'dp-code-' + r.mode} class="input tabular-nums" bind:value={f.codes[r.mode]} placeholder={String(r.defaultCode)} inputmode="numeric" autocomplete="off"
                  aria-invalid={errs['codes.' + r.mode] ? 'true' : undefined} aria-describedby={errs['codes.' + r.mode] ? 'dp-code-err-' + r.mode : undefined} />
                {#if errs['codes.' + r.mode]}<p id={'dp-code-err-' + r.mode} class="mt-1 text-xs text-danger" role="alert">{errs['codes.' + r.mode]}</p>{/if}
              </div>
              {#if hints}
              <div role="cell">
                {#if hintFor(r.mode, r.digits)}
                  <p class="text-xs text-muted">{hintFor(r.mode, r.digits)}</p>
                {:else}
                  <span class="text-sm text-muted sm:pt-1.5" aria-label="Not dialed">—</span>
                {/if}
              </div>
              {/if}
            </div>
          {/each}
        </div>
        </div>
      </fieldset>
      <SaveBar {changed} {busy} ondiscard={discard} />
    </form>
  </section>
{:else if info}
  <p class="text-sm text-muted">There is no dial plan here: it needs a DMR or YSF hat or a sound-chip radio.</p>
{/if}
