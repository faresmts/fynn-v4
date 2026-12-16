<script lang="ts">
  import Icon from './Icon.svelte';

  let { api }: { api: <T>(path: string, method?: string) => Promise<T> } = $props();

  const services = [
    {
      id: 'water', title: 'Água', provider: 'SAAE Sobral', icon: 'drop',
      url: 'https://sobral.agenciavirtual.gestaosaneamentoweb.com.br/',
      fields: [{ key: 'enrollment', label: 'Inscrição' }, { key: 'cpf', label: 'CPF' }],
    },
    {
      id: 'power', title: 'Luz', provider: 'Enel Ceará', icon: 'bolt',
      url: 'https://www.enel.com.br/content/enel-br/pt-ceara/login.html',
      fields: [{ key: 'email', label: 'E-mail' }],
    },
    {
      id: 'internet', title: 'Internet', provider: 'Sobralnet', icon: 'wifi',
      url: 'https://portal.sobralnet.com.br/auth/login',
      fields: [{ key: 'username', label: 'Usuário' }, { key: 'password', label: 'Senha' }],
    },
  ] as const;

  type Service = typeof services[number]['id'];
  type Access = Record<string, string>;
  let shown = $state<Partial<Record<Service, Access>>>({});
  let loading = $state<Partial<Record<Service, boolean>>>({});
  let errors = $state<Partial<Record<Service, string>>>({});
  let copied = $state<Partial<Record<Service, string>>>({});

  async function toggleAccess(service: Service) {
    if (shown[service]) {
      delete shown[service];
      delete copied[service];
      return;
    }
    loading[service] = true;
    delete errors[service];
    try {
      shown[service] = await api<Access>('/utility-accounts/' + service + '/access', 'POST');
    } catch (error) {
      errors[service] = (error as Error).message;
    } finally {
      loading[service] = false;
    }
  }

  async function copy(service: Service, key: string) {
    const value = shown[service]?.[key];
    if (!value) return;
    delete errors[service];
    try {
      await navigator.clipboard.writeText(value);
      copied[service] = key;
    } catch {
      errors[service] = 'Não foi possível copiar. Você pode selecionar o dado na tela.';
    }
  }
</script>

<div class="utility-grid">
  {#each services as service (service.id)}
    <section class="panel utility-card {service.id}" aria-labelledby={'utility-' + service.id}>
      <header>
        <span class="service-icon"><Icon name={service.icon} size={23} /></span>
        <div>
          <h2 id={'utility-' + service.id}>{service.title}</h2>
          <p>{service.provider}</p>
        </div>
      </header>

      <div class="service-actions">
        <a class="primary" href={service.url} target="_blank" rel="noopener noreferrer"
          aria-label={'Abrir portal de ' + service.provider}>
          Abrir portal <Icon name="external" size={16} />
        </a>
        <button type="button" class="secondary" disabled={loading[service.id]}
          aria-expanded={!!shown[service.id]} aria-label={(shown[service.id] ? 'Ocultar' : 'Mostrar') + ' acesso de ' + service.provider}
          onclick={() => toggleAccess(service.id)}>
          <Icon name={shown[service.id] ? 'hidden' : 'eye'} size={16} />
          {loading[service.id] ? 'Carregando…' : shown[service.id] ? 'Ocultar acesso' : 'Mostrar acesso'}
        </button>
      </div>

      {#if shown[service.id]}
        <dl class="access-list">
          {#each service.fields as field (field.key)}
            <div class="access-field">
              <div>
                <dt>{field.label}</dt>
                <dd>{shown[service.id]?.[field.key]}</dd>
              </div>
              <button type="button" class="icon-button copy" aria-label={'Copiar ' + field.label + ' de ' + service.provider}
                title={'Copiar ' + field.label} onclick={() => copy(service.id, field.key)}>
                <Icon name={copied[service.id] === field.key ? 'check' : 'copy'} size={16} />
              </button>
            </div>
          {/each}
        </dl>
        {#if copied[service.id]}<p class="access-feedback" role="status">Copiado.</p>{/if}
      {/if}
      {#if errors[service.id]}<p class="form-error" role="alert">{errors[service.id]}</p>{/if}
    </section>
  {/each}
</div>

<style>
  .utility-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 285px), 1fr));
    gap: 16px;
    align-items: start;
  }
  .utility-card { display: grid; gap: 18px; min-width: 0; }
  .utility-card header { display: flex; align-items: center; gap: 13px; }
  h2 { font-size: 1.15rem; }
  header p { font-size: .85rem; }
  .service-icon {
    width: 46px;
    height: 46px;
    display: grid;
    place-items: center;
    border-radius: 12px;
    background: #e8f2ff;
    color: #1764ce;
  }
  .power .service-icon { background: #fff2d9; color: #895406; }
  .internet .service-icon { background: #edebff; color: #5941b2; }
  .service-actions { display: flex; flex-wrap: wrap; gap: 8px; }
  .service-actions .primary, .service-actions .secondary { min-height: 40px; }
  .access-list { display: grid; gap: 8px; margin: 0; }
  .access-field {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 10px;
    align-items: center;
    padding: 10px 12px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--surface-muted);
  }
  dt { font-size: .75rem; color: var(--muted); }
  dd { margin: 3px 0 0; overflow-wrap: anywhere; font-size: .85rem; user-select: all; }
  .copy { min-width: 34px; min-height: 34px; }
  .access-feedback { font-size: .8rem; }
</style>
