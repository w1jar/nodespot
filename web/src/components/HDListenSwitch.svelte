<script lang="ts">
  // "HD in Listen", a setting of this browser: in the HD popup of the ASL tile and in the audio panel.
  import { audio, setListenHD } from '../lib/audioprefs.svelte';
</script>

<label class="set-switch"><input type="checkbox" checked={audio.hd} onchange={(e) => setListenHD(e.currentTarget.checked)} data-testid="hd-listen" /><span>HD in Listen<span class="block text-xs text-muted">Only in this browser. Off uses much less data, good on a phone.</span></span></label>
