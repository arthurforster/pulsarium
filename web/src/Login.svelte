<!-- Logs in. A temporary password is replaced on the way. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import { api, stay } from './api'
  import { explain, t } from './i18n'

  let { onlogin }: { onlogin: () => Promise<void> } = $props()
  let first = $state('')
  let name = $state('')
  let password = $state('')
  let staying = $state(stay.wanted)
  /** what the user has to choose: a password, or an account at the very first login */
  let choose = $state<'password' | 'account'>()
  let newName = $state('')
  let newPassword = $state('')
  let error = $state('')
  let busy = $state(false)

  onMount(() => {
    api<{ first: string }>('GET', 'session').then((a) => (first = a.first), () => {})
  })

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    busy = true
    stay.wanted = staying
    error = ''
    try {
      const answer = await api<{ choose?: typeof choose; name?: string }>('POST', 'session', {
        name,
        password,
        new_name: newName,
        new_password: newPassword,
        stay: staying,
      })
      if (answer.choose) {
        choose = answer.choose
        newName = answer.name ?? ''
      } else await onlogin()
    } catch (e) {
      error = explain(e)
    }
    busy = false
  }
</script>

{#if !choose}
  <form class="stack" onsubmit={submit}>
    <header>
      <h1>{t.loginTitle}</h1>
      <p class="soft">{first === 'default' ? t.firstDefault : first === 'token' ? t.firstToken : t.loginHint}</p>
    </header>
    <label><span class="soft">{t.username}</span><input bind:value={name} autocomplete="username" autocapitalize="none" required /></label>
    <label><span class="soft">{t.password}</span><input type="password" bind:value={password} autocomplete="current-password" required /></label>
    <label class="check"><input type="checkbox" bind:checked={staying} />{t.stay}</label>
    <button class="primary" disabled={busy}>{t.login}</button>
  </form>
{:else}
  <form class="stack" onsubmit={submit}>
    <header>
      <h1>{choose === 'account' ? t.accountTitle : t.passwordTitle}</h1>
      <p class="soft">{choose === 'account' ? t.accountHint : t.passwordHint}</p>
    </header>
    {#if choose === 'account'}
      <label>
        <span class="soft">{t.username}</span>
        <input bind:value={newName} maxlength="40" autocomplete="username" autocapitalize="none" required />
      </label>
    {:else}
      <!-- Password managers want a name next to the password. -->
      <input value={name} autocomplete="username" readonly hidden />
    {/if}
    <label>
      <span class="soft">{t.newPassword}</span>
      <input type="password" bind:value={newPassword} minlength="10" maxlength="200" autocomplete="new-password" required />
    </label>
    <button class="primary" disabled={busy}>{t.done}</button>
  </form>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
  .check {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    min-height: 2.75rem;
  }

  .check input {
    width: 1.25rem;
    min-height: 1.25rem;
    accent-color: var(--pulse);
  }

  header {
    display: grid;
    gap: 0.6rem;
  }
</style>
