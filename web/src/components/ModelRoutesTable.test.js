import React, { act } from 'react';
import { createRoot } from 'react-dom/client';
import ModelRoutesTable from './ModelRoutesTable';
import { API, showError } from '../helpers';

jest.mock('../helpers', () => ({
  API: {
    get: jest.fn(),
    post: jest.fn(),
    put: jest.fn(),
  },
  copy: jest.fn(),
  showError: jest.fn(),
  showSuccess: jest.fn(),
}));

global.IS_REACT_ACT_ENVIRONMENT = true;

const route = {
  id: 1,
  display_model_name: 'gpt-4o',
  model_name: 'gpt-4o',
  provider_id: 10,
  provider_name: 'OpenAI',
  provider_base_url: 'https://api.openai.com/v1',
  provider_status: 1,
  provider_token_id: 20,
  token_name: 'primary token',
  token_group_name: 'default',
  token_unlimited_quota: false,
  token_remain_quota: 250000,
  token_used_quota: 750000,
  allow_codex: false,
  allow_cc: false,
  block_clients: false,
  token_status: 1,
  enabled: true,
  priority: 100,
  weight: 10,
  billing_type: 'per_token',
  group_ratio: 1,
  prompt_price_per_1m: 1,
  completion_price_per_1m: 2,
  recent_usage_cost_usd: 0,
  value_score: 1,
  usage_window_hours: 24,
  base_weight_factor: 1,
  value_score_factor: 1,
  health_adjustment_enabled: true,
  health_value: 0,
  health_success_count: 3,
  health_error_count: 0,
  health_sample_count: 3,
  effective_share_percent: 100,
  cooldown_in_cooldown: false,
  cooldown_reason: '',
  cooldown_remaining_secs: 0,
  cooldown_half_open: false,
  cooldown_half_open_inflight: 0,
  system_prompt_id: null,
};

const promptResponse = (data) => ({ data: { success: true, data } });
const deferred = () => {
  let resolve;
  let reject;
  const promise = new Promise((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
};

const setApiLists = (routes, prompts) => {
  API.get.mockImplementation((url) => Promise.resolve(
    url === '/api/system-prompt/' ? promptResponse(prompts) : promptResponse(routes)
  ));
};

const getDetailRouteProviderNames = () => (
  [...document.querySelectorAll('.routes-detail-scroller tbody tr')]
    .filter((row) => row.querySelector('.routes-status-toggle'))
    .map((row) => row.firstElementChild.textContent)
);

describe('ModelRoutesTable', () => {
  let container;
  let root;

  beforeEach(() => {
    setApiLists([route], []);
    API.post.mockResolvedValue({
      data: {
        success: true,
      },
    });
    API.put.mockResolvedValue({
      data: {
        success: true,
      },
    });
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => {
      root.unmount();
    });
    document.body.removeChild(container);
    jest.clearAllMocks();
  });

  it('uses a button-style switch for route status changes', async () => {
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const statusSwitch = document.querySelector('.routes-status-toggle');

    expect(statusSwitch).not.toBeNull();
    expect(statusSwitch.tagName).toBe('BUTTON');
    expect(statusSwitch.getAttribute('role')).toBe('switch');
    expect(statusSwitch.getAttribute('aria-checked')).toBe('true');
    expect(document.querySelector('.routes-status-select')).toBeNull();

    await act(async () => {
      statusSwitch.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    expect(statusSwitch.getAttribute('aria-checked')).toBe('false');
    expect(statusSwitch.textContent).toContain('禁用');
  });

  it('shows the raw model name when a route is grouped by a normalized alias', async () => {
    setApiLists([{ ...route, model_name: 'deepseek/deepseek-v4-flash' }], []);
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    expect(document.body.textContent).toContain('deepseek/deepseek-v4-flash');
    expect(document.body.textContent).toContain('原始模型');
  });
  it('renders cooldown cause diagnostics when provided by the overview API', async () => {
    setApiLists([{ ...route,
      cooldown_in_cooldown: true,
      cooldown_reason: 'token',
      cooldown_remaining_secs: 47,
      cooldown_cause_reason_code: 'rate_limited',
      cooldown_cause_http_status: 429,
      cooldown_cause_message: 'Too many requests',
      cooldown_trigger_count: 4,
    }], []);
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });
    expect(document.body.textContent).toContain('Token冷却');
    expect(document.body.textContent).toContain('HTTP 429');
    expect(document.body.textContent).toContain('连续失败 4 次');
    expect(document.querySelector('[title="Too many requests"]')).not.toBeNull();
  });

  it('saves disabled route drafts with enabled false', async () => {
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const statusSwitch = document.querySelector('.routes-status-toggle');
    await act(async () => {
      statusSwitch.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    const saveButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.includes('\u4fdd\u5b58\u53d8\u66f4'));
    expect(saveButton).not.toBeUndefined();

    await act(async () => {
      saveButton.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    expect(API.post).toHaveBeenCalledWith('/api/route/batch-update', {
      items: [
        {
          id: 1,
          enabled: false,
        },
      ],
    });
  });

  it('keeps saved status visible when overview reload fails after saving', async () => {
    let overviewRequests = 0;
    API.get.mockImplementation((url) => {
      if (url === '/api/system-prompt/') return Promise.resolve(promptResponse([]));
      overviewRequests += 1;
      return Promise.resolve(overviewRequests === 1 ? promptResponse([route]) : {
        data: { success: false, message: '未登录或登录已过期，请重新登录' },
      });
    });

    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    await act(async () => {
      document.querySelector('.routes-status-toggle').dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    const saveButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.includes('\u4fdd\u5b58\u53d8\u66f4'));

    await act(async () => {
      saveButton.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    const statusSwitchAfterFailedReload = document.querySelector('.routes-status-toggle');
    expect(statusSwitchAfterFailedReload.getAttribute('aria-checked')).toBe('false');
    expect(statusSwitchAfterFailedReload.textContent).toContain('禁用');
  });

  it('does not render manual priority or weight batch controls', async () => {
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    expect(document.querySelectorAll('.routes-number-input')).toHaveLength(0);
  });

  it('uses two buttons for bulk route status drafts without saving immediately', async () => {
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const batchStatusButtons = [...document.querySelectorAll('.routes-batch-status-button')];

    expect(batchStatusButtons).toHaveLength(2);
    expect(batchStatusButtons.map((button) => button.textContent.trim())).toEqual(['全部启用', '全部禁用']);
    expect(document.querySelector('select.routes-batch-status-select')).toBeNull();

    await act(async () => {
      batchStatusButtons[1].dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    expect(document.querySelector('.routes-status-toggle').getAttribute('aria-checked')).toBe('false');
    expect(API.post).not.toHaveBeenCalled();
  });

  it('updates route client restrictions from the route list', async () => {
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const toggles = [...document.querySelectorAll('.routes-token-client-toggle')];
    expect(toggles).toHaveLength(3);
    expect(toggles.map((item) => item.closest('label').textContent.trim())).toEqual(['Codex', 'CC', '全禁用']);

    await act(async () => {
      toggles[2].dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    expect(API.put).toHaveBeenCalledWith('/api/route/1', {
      id: 1,
      allow_codex: false,
      allow_cc: false,
      block_clients: true,
    });
  });

  it('shows route prices in the route list', async () => {
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const detailPanelText = document.querySelector('.routes-detail-scroller').textContent;

    expect(detailPanelText).toContain('价格');
    expect(detailPanelText).toContain('输入 $1.0000 / 1M');
    expect(detailPanelText).toContain('输出 $2.0000 / 1M');
  });

  it('shows synchronized token quota for every route row', async () => {
    setApiLists([
          route,
          {
            ...route,
            id: 2,
            provider_id: 11,
            provider_name: 'HasQuotaDespiteUnlimited',
            provider_token_id: 21,
            token_unlimited_quota: true,
            token_remain_quota: 1500000,
            token_used_quota: 0,
          },
          {
            ...route,
            id: 3,
            provider_id: 12,
            provider_name: 'UseAccountBalance',
            provider_balance: '$5041.04',
            provider_token_id: 22,
            token_unlimited_quota: true,
            token_remain_quota: 0,
            token_used_quota: 0,
          },
          {
            ...route,
            id: 4,
            provider_id: 13,
            provider_name: 'TrueUnlimited',
            provider_balance: '',
            provider_token_id: 23,
            token_unlimited_quota: true,
            token_remain_quota: null,
            token_used_quota: null,
          },
          {
            ...route,
            id: 5,
            provider_id: 14,
            provider_name: 'Missing',
            provider_token_id: 24,
            token_unlimited_quota: false,
            token_remain_quota: null,
            token_used_quota: null,
          },
        ], []);

    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    expect(document.querySelector('.routes-detail-scroller thead').textContent)
      .toContain('\u4ee4\u724c\u989d\u5ea6');
    const quotaValues = [...document.querySelectorAll('.routes-token-quota')]
      .map((node) => node.textContent.trim());
    expect(quotaValues).toContain('$0.50');
    expect(quotaValues).toContain('$3.00');
    expect(quotaValues).toContain('$5041.04');
    expect(quotaValues).toContain('\u65e0\u9650');
    expect(quotaValues.filter(v => v === '\u2014')).toHaveLength(1);
  });

  it('keeps health value display concise in the route list', async () => {
    setApiLists([
          {
            ...route,
            health_value: -2,
            health_success_count: 5,
            health_error_count: 2,
            health_sample_count: 7,
          },
        ], []);

    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const detailPanelText = document.querySelector('.routes-detail-scroller').textContent;

    expect(detailPanelText).toContain('健康值 -2');
    expect(detailPanelText).not.toContain('每失败');
    expect(detailPanelText).not.toContain('统计周期');
    expect(detailPanelText).not.toContain('样本');
  });

  it('sorts detail routes when clicking sortable detail headers', async () => {
    setApiLists([
          route,
          {
            ...route,
            id: 2,
            provider_id: 11,
            provider_name: 'Anthropic',
            provider_token_id: 21,
            token_name: 'backup token',
            health_success_count: 0,
          },
        ], []);

    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const sortableHeaders = [...document.querySelectorAll('.routes-detail-sort-header')];
    expect(sortableHeaders).toHaveLength(5);

    await act(async () => {
      sortableHeaders[1].dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });
    expect(getDetailRouteProviderNames()[0]).toContain('Anthropic');

    await act(async () => {
      sortableHeaders[1].dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });
    expect(getDetailRouteProviderNames()[0]).toContain('OpenAI');
  });

  it('lists prompts for every model and reflects the current binding', async () => {
    setApiLists([
      { ...route, system_prompt_id: 7 },
      { ...route, id: 2, model_name: 'claude-3', display_model_name: 'claude-3', provider_id: 11 },
    ], [
      { id: 7, name: 'GPT preset', model_name: 'gpt-4o' },
      { id: 8, name: 'Claude preset', model_name: 'claude-3' },
      { id: 9, name: 'Near match', model_name: 'GPT-4O' },
    ]);

    await act(async () => root.render(<ModelRoutesTable />));

    expect(API.get).toHaveBeenCalledWith('/api/system-prompt/');
    const gptModel = [...document.querySelectorAll('.routes-model-item')]
      .find((button) => button.textContent.includes('gpt-4o'));
    await act(async () => gptModel.dispatchEvent(new MouseEvent('click', { bubbles: true })));
    let selector = document.querySelector('.routes-system-prompt-select');
    expect([...selector.options].map((option) => option.textContent)).toEqual(['无系统提示词', 'Claude preset', 'GPT preset', 'Near match']);
    expect(selector.value).toBe('7');

    const claudeModel = [...document.querySelectorAll('.routes-model-item')]
      .find((button) => button.textContent.includes('claude-3'));
    await act(async () => claudeModel.dispatchEvent(new MouseEvent('click', { bubbles: true })));
    selector = document.querySelector('.routes-system-prompt-select');
    expect([...selector.options].map((option) => option.textContent)).toEqual(['无系统提示词', 'Claude preset', 'GPT preset', 'Near match']);
    expect(selector.value).toBe('');
  });

  it('sends numeric bindings, explicit null clears, and omits unchanged prompt fields', async () => {
    setApiLists([
      { ...route, system_prompt_id: null },
      { ...route, id: 2, provider_id: 11, provider_name: 'Backup', system_prompt_id: 7 },
      { ...route, id: 3, provider_id: 12, provider_name: 'Unchanged', system_prompt_id: null },
    ], [
      { id: 7, name: 'Existing', model_name: 'gpt-4o' },
      { id: 8, name: 'Replacement', model_name: 'gpt-4o' },
    ]);

    await act(async () => root.render(<ModelRoutesTable />));
    const rows = [...document.querySelectorAll('.routes-detail-scroller tbody tr')]
      .filter((row) => row.querySelector('.routes-system-prompt-select'));
    const selectorFor = (provider) => rows
      .find((row) => row.firstElementChild.textContent.includes(provider))
      .querySelector('.routes-system-prompt-select');
    await act(async () => {
      selectorFor('OpenAI').value = '8';
      selectorFor('OpenAI').dispatchEvent(new Event('change', { bubbles: true }));
      selectorFor('Backup').value = '';
      selectorFor('Backup').dispatchEvent(new Event('change', { bubbles: true }));
      rows.find((row) => row.firstElementChild.textContent.includes('Unchanged'))
        .querySelector('.routes-status-toggle').dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    const saveButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.includes('保存变更'));
    await act(async () => saveButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));

    expect(API.post).toHaveBeenCalledWith('/api/route/batch-update', {
      items: expect.arrayContaining([
        { id: 1, system_prompt_id: 8 },
        { id: 2, system_prompt_id: null },
        { id: 3, enabled: false },
      ]),
    });
  });

  it('exposes cross-model prompts for existing route bindings', async () => {
    setApiLists([{ ...route, system_prompt_id: 8 }], [
      { id: 8, name: 'Claude only', model_name: 'claude-3' },
    ]);

    await act(async () => root.render(<ModelRoutesTable />));

    const selector = document.querySelector('.routes-system-prompt-select');
    expect([...selector.options].map((option) => option.textContent)).toEqual(['无系统提示词', 'Claude only']);
    expect(selector.value).toBe('8');
  });

  it('reports prompt list failures without changing the route binding', async () => {
    API.get.mockImplementation((url) => Promise.resolve(url === '/api/system-prompt/'
      ? { data: { success: false, message: 'prompt service unavailable' } }
      : promptResponse([{ ...route, system_prompt_id: 7 }])));

    await act(async () => root.render(<ModelRoutesTable />));

    expect(showError).toHaveBeenCalledWith('prompt service unavailable');
    const selector = document.querySelector('.routes-system-prompt-select');
    expect(selector.value).toBe('7');
    expect(selector.disabled).toBe(true);
    expect([...selector.options].map((option) => option.textContent)).toEqual([
      '系统提示词加载失败 (#7)',
    ]);
  });

  it('preserves unsaved status and prompt drafts across manual refresh', async () => {
    setApiLists([{ ...route, system_prompt_id: null }], [
      { id: 7, name: 'GPT preset', model_name: 'gpt-4o' },
    ]);
    await act(async () => root.render(<ModelRoutesTable />));

    const selector = document.querySelector('.routes-system-prompt-select');
    await act(async () => {
      selector.value = '7';
      selector.dispatchEvent(new Event('change', { bubbles: true }));
      document.querySelector('.routes-status-toggle').dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });
    const refreshButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.trim() === '刷新');
    await act(async () => refreshButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));

    expect(document.querySelector('.routes-status-toggle').getAttribute('aria-checked')).toBe('false');
    expect(document.querySelector('.routes-system-prompt-select').value).toBe('7');
    expect(document.body.textContent).toContain('待保存 1 条');
  });

  it('disables all draft controls through save and overview reload', async () => {
    const saveRequest = deferred();
    const reloadRequest = deferred();
    let overviewRequests = 0;
    API.post.mockReturnValue(saveRequest.promise);
    API.get.mockImplementation((url) => {
      if (url === '/api/system-prompt/') return Promise.resolve(promptResponse([
        { id: 7, name: 'GPT preset', model_name: 'gpt-4o' },
      ]));
      overviewRequests += 1;
      return overviewRequests === 1 ? Promise.resolve(promptResponse([route])) : reloadRequest.promise;
    });
    await act(async () => root.render(<ModelRoutesTable />));
    await act(async () => document.querySelector('.routes-status-toggle')
      .dispatchEvent(new MouseEvent('click', { bubbles: true })));
    const saveButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.includes('保存变更'));

    act(() => saveButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));
    expect(document.querySelector('.routes-status-toggle').disabled).toBe(true);
    expect(document.querySelector('.routes-system-prompt-select').disabled).toBe(true);
    expect([...document.querySelectorAll('.routes-batch-status-button')].every((button) => button.disabled)).toBe(true);

    await act(async () => saveRequest.resolve({ data: { success: true } }));
    expect(document.querySelector('.routes-status-toggle').disabled).toBe(true);
    expect(document.querySelector('.routes-system-prompt-select').disabled).toBe(true);

    await act(async () => reloadRequest.resolve(promptResponse([{ ...route, enabled: false }])));
    expect(document.querySelector('.routes-status-toggle').disabled).toBe(false);
    expect(document.querySelector('.routes-status-toggle').getAttribute('aria-checked')).toBe('false');
  });

  it('shows a disabled loading state until the prompt request completes', async () => {
    const promptRequest = deferred();
    API.get.mockImplementation((url) => (
      url === '/api/system-prompt/' ? promptRequest.promise : Promise.resolve(promptResponse([{ ...route, system_prompt_id: 7 }]))
    ));

    await act(async () => root.render(<ModelRoutesTable />));
    let selector = document.querySelector('.routes-system-prompt-select');
    expect(selector.disabled).toBe(true);
    expect([...selector.options].map((option) => option.textContent)).toEqual(['系统提示词加载中...']);

    await act(async () => promptRequest.resolve(promptResponse([
      { id: 7, name: 'GPT preset', model_name: 'gpt-4o' },
    ])));
    selector = document.querySelector('.routes-system-prompt-select');
    expect(selector.disabled).toBe(false);
    expect(selector.value).toBe('7');
    expect([...selector.options].map((option) => option.textContent)).toEqual(['无系统提示词', 'GPT preset']);
  });

  it('keeps drafts and unlocks controls when the save request rejects', async () => {
    API.post.mockRejectedValue(new Error('network down'));
    await act(async () => root.render(<ModelRoutesTable />));
    await act(async () => document.querySelector('.routes-status-toggle')
      .dispatchEvent(new MouseEvent('click', { bubbles: true })));
    const saveButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.includes('保存变更'));

    await act(async () => saveButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));

    expect(showError).toHaveBeenCalledWith('保存失败');
    expect(document.querySelector('.routes-status-toggle').disabled).toBe(false);
    expect(document.querySelector('.routes-status-toggle').getAttribute('aria-checked')).toBe('false');
    expect(document.body.textContent).toContain('待保存 1 条');
  });

  it('clears drafts when refreshed server values match enabled and prompt edits', async () => {
    let overviewRequests = 0;
    API.get.mockImplementation((url) => {
      if (url === '/api/system-prompt/') return Promise.resolve(promptResponse([
        { id: 7, name: 'GPT preset', model_name: 'gpt-4o' },
      ]));
      overviewRequests += 1;
      return Promise.resolve(promptResponse([overviewRequests === 1
        ? route
        : { ...route, enabled: false, system_prompt_id: '7' }]));
    });
    await act(async () => root.render(<ModelRoutesTable />));
    await act(async () => {
      document.querySelector('.routes-status-toggle').dispatchEvent(new MouseEvent('click', { bubbles: true }));
      const selector = document.querySelector('.routes-system-prompt-select');
      selector.value = '7';
      selector.dispatchEvent(new Event('change', { bubbles: true }));
    });
    expect(document.body.textContent).toContain('待保存 1 条');

    const refreshButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.trim() === '刷新');
    await act(async () => refreshButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));

    const saveButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.includes('保存变更'));
    expect(document.body.textContent).toContain('待保存 0 条');
    expect(saveButton.disabled).toBe(true);
    saveButton.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    expect(API.post).not.toHaveBeenCalled();
  });

  it('resets a single route health and cooldown from the row action button', async () => {
    window.confirm = jest.fn(() => true);
    await act(async () => root.render(<ModelRoutesTable />));

    const resetButton = document.querySelector('.routes-reset-button');
    expect(resetButton).not.toBeNull();
    expect(resetButton.textContent).toContain('重置');

    await act(async () => resetButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));

    expect(window.confirm).toHaveBeenCalled();
    expect(API.post).toHaveBeenCalledWith('/api/route/1/reset');
  });

  it('does not reset a route when the confirmation is dismissed', async () => {
    window.confirm = jest.fn(() => false);
    await act(async () => root.render(<ModelRoutesTable />));

    const resetButton = document.querySelector('.routes-reset-button');
    await act(async () => resetButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));

    expect(window.confirm).toHaveBeenCalled();
    expect(API.post).not.toHaveBeenCalled();
  });

  it('saves the reasoning_content compatibility switch through batch update', async () => {
    await act(async () => {
      root.render(<ModelRoutesTable />);
    });

    const toggle = document.querySelector('.routes-normalize-reasoning-toggle');
    expect(toggle).not.toBeNull();
    expect(toggle.checked).toBe(false);

    await act(async () => {
      toggle.click();
    });
    expect(toggle.checked).toBe(true);

    const saveButton = [...document.querySelectorAll('button')]
      .find((button) => button.textContent.includes('保存变更'));
    expect(saveButton).not.toBeUndefined();
    await act(async () => {
      saveButton.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    expect(API.post).toHaveBeenCalledWith('/api/route/batch-update', {
      items: [
        {
          id: 1,
          normalize_reasoning_content: true,
        },
      ],
    });
  });
});
