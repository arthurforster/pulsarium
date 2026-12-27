<!-- The page behind a link from an assistant. It works without a login. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type Setup } from './api'
  import BrandGrid from './BrandGrid.svelte'
  import { brands } from './brands'
  import { t } from './i18n'
  import PhoneSteps from './PhoneSteps.svelte'
  import Sheet from './Sheet.svelte'

  let { code }: { code: string } = $props()
  let valid = $state<boolean>()
  /** The QR code contains the brand that was chosen on the computer. */
  let chosen = $state(brands.find((brand) => brand.id === location.hash.slice(1)))

  const load = () => api<Setup>('GET', `connect/${code}?brand=${chosen?.id ?? ''}`)
  const close = () => (chosen = undefined)

  onMount(async () => {
    valid = await load().then(
      () => true,
      () => false,
    )
  })
</script>

{#if valid}
  <header>
    <h1>{t.title}</h1>
    <p class="soft">{t.subtitle}</p>
  </header>
  <BrandGrid onchoose={(brand) => (chosen = brand)} />
  {#if chosen}
    {const brand = $derived(chosen)}
    <Sheet title={brand.name ? t.connect(brand.name) : t.connectOther} onclose={close}>
      <PhoneSteps {brand} {load} onclose={close} />
    </Sheet>
  {/if}
{:else if valid === false}
  <header>
    <h1>{t.expiredTitle}</h1>
    <p class="soft">{t.expiredHint}</p>
  </header>
{/if}

<style>
  p {
    margin-top: 0.6rem;
  }
</style>
