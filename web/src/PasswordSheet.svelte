<!-- Changes the password of the user. -->
<script lang="ts">
  import { api, stay } from './api'
  import { explain, t } from './i18n'
  import Sheet from './Sheet.svelte'

  let { name, onclose }: { name: string; onclose: () => void } = $props()
  let password = $state('')
  let newPassword = $state('')
  let error = $state('')
  let busy = $state(false)

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    busy = true
    error = ''
    try {
      await api('POST', 'session', { name, password, new_password: newPassword, stay: stay.wanted })
      onclose()
    } catch (e) {
      error = explain(e)
    }
    busy = false
  }
</script>

<Sheet title={t.changePassword} {onclose}>
  <form class="stack" onsubmit={submit}>
    <input value={name} autocomplete="username" readonly hidden />
    <label><span class="soft">{t.oldPassword}</span><input type="password" bind:value={password} autocomplete="current-password" required /></label>
    <label>
      <span class="soft">{t.newPassword}</span>
      <input type="password" bind:value={newPassword} minlength="10" maxlength="200" autocomplete="new-password" required />
    </label>
    <button class="primary" disabled={busy}>{t.saveName}</button>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
  </form>
</Sheet>
