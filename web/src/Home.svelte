<script lang="ts">
  import { AppWindow, CloudDownload, KeyRound, LogIn, LogOut, RefreshCw, Smartphone, Unplug } from '@lucide/svelte'
  import { type Account, api, type Api, ownerId, type Setup, type State } from './api'
  import BrandGrid from './BrandGrid.svelte'
  import { type Brand, brands } from './brands'
  import Connection from './Connection.svelte'
  import Copy from './Copy.svelte'
  import { ago, explain, t } from './i18n'
  import PasswordSheet from './PasswordSheet.svelte'
  import PhoneSteps from './PhoneSteps.svelte'
  import Pulse from './Pulse.svelte'
  import Sheet from './Sheet.svelte'
  import XiaomiLogin from './XiaomiLogin.svelte'

  let { status, refresh }: { status: State; refresh: () => Promise<void> } = $props()

  let chosen = $state<Brand>()
  let region = $state<string>() // of the account to connect again
  let error = $state('')
  let sure = $state<string>() // the account or app to disconnect at the next click
  let changing = $state(false) // the password

  const phone = $derived(Boolean(status.phone.last_upload || status.phone.last_contact))
  const connected = $derived(phone || status.accounts.length > 0)
  const alive = $derived(Boolean(status.phone.last_upload || status.accounts.some((a) => a.last_sync)))
  /** the name for the login of the user, who can look at somebody else */
  const username = $derived(status.people.find(({ id }) => !status.owner || id === ownerId)?.name ?? '')
  const name = $derived(status.people.find(({ id }) => id === status.person)?.name)

  /** own calls the service for the person that the page shows. */
  const own: Api = (method, path, body) => api(method, `${path}${path.includes('?') ? '&' : '?'}person=${status.person}`, body)

  const brandOf = (a: Account) => brands.find(({ id }) => id === a.vendor)!

  function when(seconds?: number): string {
    return seconds ? t.lastData(ago(seconds)) : t.noData
  }

  function describe(a: Account): string {
    if (sure === a.id) return t.disconnectSure
    if (a.refused) return t.refused(brandOf(a).name)
    if (status.syncing) return t.syncing
    return a.last_error ? t.errors.failed! : when(a.last_sync)
  }

  /** real leaves out the entry for values that somebody typed in. */
  const real = (devices: string[] | null) => (devices ?? []).filter((name) => name !== 'Add data')

  /** title names a single device and counts several, which details then names. */
  function title(devices: string[], fallback: string): string {
    return devices.length > 1 ? t.devices(devices.length) : (devices[0] ?? fallback)
  }

  const details = (devices: string[]) => (devices.length > 1 ? devices : [])

  /** inRegion adds the region if there are several accounts. */
  function inRegion(text: string, { region }: Account): string {
    return region && status.accounts.length > 1 ? `${text} · ${t.regions[region] ?? region}` : text
  }

  async function act(call: Promise<unknown>) {
    error = ''
    try {
      await call
    } catch (e) {
      error = explain(e)
    }
    await refresh()
  }

  /** disconnect calls path to end a connection, after a second click. */
  function disconnect(id: string, path: string) {
    if (sure !== id) {
      sure = id
      setTimeout(() => (sure = undefined), 4000)
      return
    }
    sure = undefined
    return act(own('DELETE', path))
  }

  function reconnect(a: Account) {
    region = a.region
    chosen = brandOf(a)
  }

  const close = () => {
    chosen = region = undefined
    void refresh()
  }
</script>

{#snippet unplug(id: string, path: string)}
  {const asked = $derived(sure === id)}
  <button class={['round', { error: asked }]} onclick={() => disconnect(id, path)} aria-label={asked ? t.disconnectSure : t.disconnect} title={t.disconnect}>
    <Unplug size={19} />
  </button>
{/snippet}

<Pulse {alive} />

<header>
  <h1>{!connected ? t.title : name ? t.titleOf(name) : t.titleConnected}</h1>
  {#if !connected}<p class="soft">{t.subtitle}</p>{/if}
</header>

{#if connected}
  <ul>
    {#each status.accounts as account (account.id)}
      {const asked = $derived(sure === account.id)}
      {const devices = $derived(real(account.devices))}
      <Connection
        icon={CloudDownload}
        title={inRegion(title(devices, t.account(brandOf(account).name)), account)}
        details={details(devices)}
        text={describe(account)}
        problem={asked || account.refused || Boolean(account.last_error && !status.syncing)}
      >
        {#if account.refused}
          <button class="round" onclick={() => reconnect(account)} aria-label={t.reconnect} title={t.reconnect}><LogIn size={19} /></button>
        {:else}
          <button class="round" onclick={() => act(own('POST', 'sync'))} disabled={status.syncing} aria-label={t.sync} title={t.sync}>
            <RefreshCw size={19} class={status.syncing ? 'spin' : ''} />
          </button>
        {/if}
        {@render unplug(account.id, `accounts?id=${account.id}`)}
      </Connection>
    {/each}
    {#if phone}
      {const devices = $derived(real(status.phone.devices))}
      <Connection icon={Smartphone} title={title(devices, t.phone)} details={details(devices)} text={when(status.phone.last_upload)} />
    {/if}
  </ul>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

<section>
  {#if connected}<h2>{t.add}</h2>{/if}
  <BrandGrid onchoose={(brand) => (chosen = brand)} />
</section>

{#if status.apps.length}
  <section>
    <h2>{t.apps}</h2>
    <ul>
      {#each status.apps as app (app.id)}
        {const asked = $derived(sure === app.id)}
        <Connection icon={AppWindow} title={app.name} text={asked ? t.disconnectSure : t.appSince(ago(app.connected))} problem={asked}>
          {@render unplug(app.id, `apps/${app.id}`)}
        </Connection>
      {/each}
    </ul>
  </section>
{/if}

<footer>
  <div><Copy label={t.claude} value={status.mcp} /></div>
  <button class="round" onclick={() => (changing = true)} aria-label={t.changePassword} title={t.changePassword}><KeyRound size={18} /></button>
  <button class="round" onclick={() => act(api('DELETE', 'session'))} aria-label={t.logout} title={t.logout}><LogOut size={18} /></button>
</footer>

{#if changing}<PasswordSheet name={username} onclose={() => (changing = false)} />{/if}
{#if chosen}
  {const brand = $derived(chosen)}
  <Sheet title={brand.name ? t.connect(brand.name) : t.connectOther} onclose={close}>
    {#if brand.id === 'xiaomi'}
      <XiaomiLogin {status} api={own} {region} {refresh} onclose={close} />
    {:else}
      <PhoneSteps {brand} load={() => own<Setup>('GET', `phone?brand=${brand.id}`)} onclose={close} />
    {/if}
  </Sheet>
{/if}

<style>
  header p {
    margin-top: 0.6rem;
  }

  ul {
    display: grid;
    gap: 0.75rem;
    padding: 0;
    list-style: none;
  }

  section {
    display: grid;
    gap: 1rem;
  }

  footer {
    display: flex;
    align-items: center;
    padding-top: 1.25rem;
    border-top: 1px solid var(--line);
  }

  footer > div {
    flex: 1;
    min-width: 0;
  }
</style>
