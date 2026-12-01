import React, { useEffect, useState } from 'react';
import { API, removeTrailingSlash, showError, showSuccess } from '../helpers';
import Button from './ui/Button';
import Input from './ui/Input';
import Card from './ui/Card';
import Textarea from './ui/Textarea';

const SystemSetting = () => {
  let [inputs, setInputs] = useState({
    PasswordLoginEnabled: '',
    PasswordRegisterEnabled: '',
    EmailVerificationEnabled: '',
    GitHubOAuthEnabled: '',
    GitHubClientId: '',
    GitHubClientSecret: '',
    Notice: '',
    SMTPServer: '',
    SMTPPort: '',
    SMTPAccount: '',
    SMTPToken: '',
    ServerAddress: '',
    Proxy: '',
    ProxyEnabled: '',
    Footer: '',
    TurnstileCheckEnabled: '',
    TurnstileSiteKey: '',
    TurnstileSecretKey: '',
    RegisterEnabled: '',
    RoutingUsageWindowHours: '24',
    RoutingBaseWeightFactor: '0.2',
    RoutingValueScoreFactor: '0.8',
    RoutingHealthAdjustmentEnabled: 'true',
    RoutingPriceGuardEnabled: 'true',
    RoutingPriceGuardMaxUnitPrice: '75',
    CooldownEnabled: 'true',
    LLMTraceEnabled: 'false',
    LLMRequestRedactionEnabled: 'false',
    LLMRedactionWords: '',
    StripSystemReminderEnabled: 'false',
    RouteModelBlocklist: '',
  });
  const [originInputs, setOriginInputs] = useState({});
  const [dbInfo, setDbInfo] = useState({ driver: '', sqlitePath: '' });
  let [loading, setLoading] = useState(false);
  let [testingProxy, setTestingProxy] = useState(false);

  const getOptions = async () => {
    const res = await API.get('/api/option/');
    const { success, message, data } = res.data;
    if (success) {
      let newInputs = {};
      data.forEach((item) => {
        newInputs[item.key] = item.value;
      });
      setInputs(newInputs);
      setOriginInputs(newInputs);
      const serverAddress = removeTrailingSlash(String(newInputs.ServerAddress || '').trim());
      if (serverAddress) {
        localStorage.setItem('server_address', serverAddress);
      } else {
        localStorage.removeItem('server_address');
      }
    } else {
      showError(message);
    }
  };

  const getSystemInfo = async () => {
    const res = await API.get('/api/option/system');
    const { success, message, data } = res.data;
    if (success) {
      setDbInfo({
        driver: String(data?.db_driver || ''),
        sqlitePath: String(data?.sqlite_path || ''),
      });
    } else if (message) {
      showError(message);
    }
  };

  useEffect(() => {
    getOptions();
    getSystemInfo();
  }, []);

  const updateOption = async (key, value) => {
    setLoading(true);
    switch (key) {
      case 'PasswordLoginEnabled':
      case 'PasswordRegisterEnabled':
      case 'EmailVerificationEnabled':
      case 'GitHubOAuthEnabled':
      case 'TurnstileCheckEnabled':
      case 'RegisterEnabled':
      case 'RoutingHealthAdjustmentEnabled':
      case 'RoutingPriceGuardEnabled':
      case 'CooldownEnabled':
      case 'StripSystemReminderEnabled':
      case 'LLMTraceEnabled':
      case 'LLMRequestRedactionEnabled':
      case 'ProxyEnabled':
        value = inputs[key] === 'true' ? 'false' : 'true';
        break;
      default:
        break;
    }
    const res = await API.put('/api/option/', {
      key,
      value,
    });
    const { success, message } = res.data;
    if (success) {
      setInputs((inputs) => ({ ...inputs, [key]: value }));
      setOriginInputs((inputs) => ({ ...inputs, [key]: value }));
      setLoading(false);
      return true;
    } else {
      showError(message);
    }
    setLoading(false);
    return false;
  };

  const handleInputChange = async (e) => {
    const { name, value } = e.target;
    if (
      name === 'Notice' ||
      name.startsWith('SMTP') ||
      name === 'ServerAddress' ||
      name === 'Proxy' ||
      name === 'GitHubClientId' ||
      name === 'GitHubClientSecret' ||
      name === 'TurnstileSiteKey' ||
      name === 'TurnstileSecretKey' ||
      name === 'RoutingUsageWindowHours' ||
      name === 'RoutingBaseWeightFactor' ||
      name === 'RoutingValueScoreFactor' ||
      name === 'RoutingPriceGuardMaxUnitPrice' ||
      name === 'RouteModelBlocklist' ||
      name === 'LLMRedactionWords'
    ) {
      setInputs((inputs) => ({ ...inputs, [name]: value }));
    } else {
      await updateOption(name, value);
    }
  };

  const handleCheckboxChange = async (name) => {
    await updateOption(name, null);
  };

  const submitServerAddress = async () => {
    let ServerAddress = removeTrailingSlash(inputs.ServerAddress);
    await updateOption('ServerAddress', ServerAddress);
    if (ServerAddress) {
      localStorage.setItem('server_address', ServerAddress);
    } else {
      localStorage.removeItem('server_address');
    }
  };

  const submitProxy = async () => {
    const nextProxy = String(inputs.Proxy || '').trim();
    if (originInputs['Proxy'] !== nextProxy) {
      await updateOption('Proxy', nextProxy);
    }
  };

  const testProxy = async () => {
    const proxy = String(inputs.Proxy || '').trim();
    if (!proxy) {
      showError('请先输入代理地址');
      return;
    }
    
    setTestingProxy(true);
    try {
      const res = await API.post('/api/option/test-proxy', {
        key: 'Proxy',
        value: proxy
      });
      const { success, message } = res.data;
      if (success) {
        showSuccess(message || '代理连接成功！');
      } else {
        showError(message || '代理连接失败');
      }
    } catch (error) {
      showError('测试代理失败：' + error.message);
    } finally {
      setTestingProxy(false);
    }
  };

  const submitSMTP = async () => {
    if (originInputs['SMTPServer'] !== inputs.SMTPServer) {
      await updateOption('SMTPServer', inputs.SMTPServer);
    }
    if (originInputs['SMTPAccount'] !== inputs.SMTPAccount) {
      await updateOption('SMTPAccount', inputs.SMTPAccount);
    }
    if (
      originInputs['SMTPPort'] !== inputs.SMTPPort &&
      inputs.SMTPPort !== ''
    ) {
      await updateOption('SMTPPort', inputs.SMTPPort);
    }
    if (
      originInputs['SMTPToken'] !== inputs.SMTPToken &&
      inputs.SMTPToken !== ''
    ) {
      await updateOption('SMTPToken', inputs.SMTPToken);
    }
  };

  const submitGitHubOAuth = async () => {
    if (originInputs['GitHubClientId'] !== inputs.GitHubClientId) {
      await updateOption('GitHubClientId', inputs.GitHubClientId);
    }
    if (
      originInputs['GitHubClientSecret'] !== inputs.GitHubClientSecret &&
      inputs.GitHubClientSecret !== ''
    ) {
      await updateOption('GitHubClientSecret', inputs.GitHubClientSecret);
    }
  };

  const submitTurnstile = async () => {
    if (originInputs['TurnstileSiteKey'] !== inputs.TurnstileSiteKey) {
      await updateOption('TurnstileSiteKey', inputs.TurnstileSiteKey);
    }
    if (
      originInputs['TurnstileSecretKey'] !== inputs.TurnstileSecretKey &&
      inputs.TurnstileSecretKey !== ''
    ) {
      await updateOption('TurnstileSecretKey', inputs.TurnstileSecretKey);
    }
  };

  const submitRoutingTuning = async () => {
    const rawWindow = Number.parseInt(String(inputs.RoutingUsageWindowHours || '').trim(), 10);
    const rawBaseFactor = Number.parseFloat(String(inputs.RoutingBaseWeightFactor || '').trim());
    const rawValueFactor = Number.parseFloat(String(inputs.RoutingValueScoreFactor || '').trim());
    const rawPriceGuardMaxUnitPrice = Number.parseFloat(String(inputs.RoutingPriceGuardMaxUnitPrice || '').trim());

    if (!Number.isInteger(rawWindow) || rawWindow < 1 || rawWindow > 720) {
      showError('统计窗口必须是 1 到 720 小时');
      return;
    }
    if (!Number.isFinite(rawBaseFactor) || rawBaseFactor < 0 || rawBaseFactor > 10) {
      showError('基础权重系数必须在 0 到 10 之间');
      return;
    }
    if (!Number.isFinite(rawValueFactor) || rawValueFactor < 0 || rawValueFactor > 10) {
      showError('性价比系数必须在 0 到 10 之间');
      return;
    }
    if (!Number.isFinite(rawPriceGuardMaxUnitPrice) || rawPriceGuardMaxUnitPrice <= 0 || rawPriceGuardMaxUnitPrice > 1000000) {
      showError('价格保护单价上限必须大于 0 且不超过 1000000');
      return;
    }

    const nextWindow = String(rawWindow);
    const nextBaseFactor = String(rawBaseFactor);
    const nextValueFactor = String(rawValueFactor);
    const nextHealthEnabled = inputs.RoutingHealthAdjustmentEnabled === 'true' ? 'true' : 'false';
    const nextPriceGuardEnabled = inputs.RoutingPriceGuardEnabled === 'true' ? 'true' : 'false';
    const nextPriceGuardMaxUnitPrice = String(rawPriceGuardMaxUnitPrice);

    if (originInputs['RoutingUsageWindowHours'] !== nextWindow) {
      await updateOption('RoutingUsageWindowHours', nextWindow);
    }
    if (originInputs['RoutingBaseWeightFactor'] !== nextBaseFactor) {
      await updateOption('RoutingBaseWeightFactor', nextBaseFactor);
    }
    if (originInputs['RoutingValueScoreFactor'] !== nextValueFactor) {
      await updateOption('RoutingValueScoreFactor', nextValueFactor);
    }
    if (originInputs['RoutingHealthAdjustmentEnabled'] !== nextHealthEnabled) {
      await updateOption('RoutingHealthAdjustmentEnabled', nextHealthEnabled);
    }
    if (originInputs['RoutingPriceGuardEnabled'] !== nextPriceGuardEnabled) {
      await updateOption('RoutingPriceGuardEnabled', nextPriceGuardEnabled);
    }
    if (originInputs['RoutingPriceGuardMaxUnitPrice'] !== nextPriceGuardMaxUnitPrice) {
      await updateOption('RoutingPriceGuardMaxUnitPrice', nextPriceGuardMaxUnitPrice);
    }
  };

  const submitModelBlocklist = async () => {
    const nextBlocklist = String(inputs.RouteModelBlocklist || '');
    if (originInputs['RouteModelBlocklist'] === nextBlocklist) {
      return;
    }
    // Client-side sanity check: allowed chars are letters, digits, "-_. *"
    // plus line separators; the server performs the authoritative validation.
    const invalid = nextBlocklist
      .split(/[\n,]+/)
      .map((item) => item.trim())
      .find((item) => item && !/^[A-Za-z0-9\-_.\/\*]+$/.test(item));
    if (invalid) {
      showError(`屏蔽模式 "${invalid}" 含有不支持的字符（只允许字母、数字、-、_、.、/ 和 *）`);
      return;
    }
    await updateOption('RouteModelBlocklist', nextBlocklist);
    showSuccess('模型屏蔽列表已保存，路由重建已在后台启动');
  };

  const submitLLMRedactionWords = async () => {
    const nextWords = String(inputs.LLMRedactionWords || '');
    if (originInputs.LLMRedactionWords === nextWords) {
      return;
    }
    if (await updateOption('LLMRedactionWords', nextWords)) {
      showSuccess('自定义敏感词已保存');
    }
  };

  const Checkbox = ({ label, name, checked, onChange }) => (
    <div style={{ display: 'flex', alignItems: 'center', marginBottom: '0.75rem' }}>
      <input
        type="checkbox"
        id={name}
        checked={checked}
        onChange={() => onChange(name)}
        style={{ marginRight: '0.5rem' }}
      />
      <label htmlFor={name} style={{ cursor: 'pointer', userSelect: 'none' }}>{label}</label>
    </div>
  );

  return (
    <div style={{ maxWidth: '800px', margin: '0 auto', display: 'flex', flexDirection: 'column', gap: '1.5rem' }}>
      <Card padding="1.5rem">
        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '0.5rem' }}>数据库信息</h3>
        <div style={{ fontSize: '0.875rem', color: 'var(--text-secondary)', marginBottom: '0.5rem' }}>
          当前数据库类型：<strong style={{ color: 'var(--text-primary)' }}>{dbInfo.driver || '-'}</strong>
        </div>
        {dbInfo.driver === 'sqlite' && (
          <div style={{ fontSize: '0.875rem', color: 'var(--text-secondary)' }}>
            SQLite 文件路径：
            <code style={{ marginLeft: '0.25rem', backgroundColor: 'var(--gray-200)', padding: '0.15rem 0.35rem' }}>
              {dbInfo.sqlitePath || '-'}
            </code>
          </div>
        )}
      </Card>

      <Card padding="1.5rem">
        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '1rem' }}>通用设置</h3>
        <div style={{ marginBottom: '1rem' }}>
          <Input
            label='服务器地址'
            placeholder='例如：https://yourdomain.com'
            value={inputs.ServerAddress}
            name='ServerAddress'
            onChange={handleInputChange}
          />
          <Button onClick={submitServerAddress} variant="secondary" disabled={loading}>更新服务器地址</Button>
        </div>

        <div style={{ marginBottom: '1rem' }}>
          <div style={{ marginBottom: '0.75rem' }}>
            <Checkbox
              checked={inputs.ProxyEnabled === 'true'}
              label='启用代理'
              name='ProxyEnabled'
              onChange={handleCheckboxChange}
            />
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(300px, 1fr))', gap: '0.5rem', marginBottom: '0.75rem' }}>
            <Input
              label='代理地址'
              placeholder='例如：http://127.0.0.1:7890 (支持 HTTP/HTTPS)'
              value={inputs.Proxy}
              name='Proxy'
              onChange={handleInputChange}
              disabled={inputs.ProxyEnabled !== 'true'}
            />
          </div>
          <div style={{ display: 'flex', gap: '0.5rem' }}>
            <Button onClick={submitProxy} variant="secondary" disabled={loading || inputs.ProxyEnabled !== 'true'}>保存代理设置</Button>
            <Button onClick={testProxy} variant="secondary" disabled={testingProxy || loading || inputs.ProxyEnabled !== 'true'}>
              {testingProxy ? '测试中...' : '测试代理'}
            </Button>
          </div>
        </div>

        <div style={{ borderTop: '1px solid var(--border-color)', margin: '1.5rem 0' }}></div>

        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '1rem' }}>审计设置</h3>
        <Checkbox
          checked={inputs.LLMTraceEnabled === 'true'}
          label='启用 LLM 上下文审计'
          name='LLMTraceEnabled'
          onChange={handleCheckboxChange}
        />
        <Checkbox
          checked={inputs.LLMRequestRedactionEnabled === 'true'}
          label='启用 LLM 出站请求脱敏'
          name='LLMRequestRedactionEnabled'
          onChange={handleCheckboxChange}
        />
        <div style={{ marginTop: '0.75rem' }}>
          <Textarea
            label='自定义敏感词（每行一个，命中请求正文中的字符串值时替换）'
            placeholder={'例如：\nmy-private-password\ninternal-project-code'}
            value={inputs.LLMRedactionWords || ''}
            name='LLMRedactionWords'
            rows={5}
            onChange={handleInputChange}
          />
          <div style={{ fontSize: '0.8rem', color: 'var(--text-secondary)', marginTop: '-0.5rem', marginBottom: '0.75rem' }}>
            自动识别常见密码字段、带标签凭据、API Token、私钥和数据库连接密码。仅处理发往上游的请求，响应保持原样。
          </div>
          <Button onClick={submitLLMRedactionWords} variant='secondary' disabled={loading}>保存自定义敏感词</Button>
        </div>

        <div style={{ borderTop: '1px solid var(--border-color)', margin: '1.5rem 0' }}></div>

        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '1rem' }}>请求转发设置</h3>
        <Checkbox
          checked={inputs.StripSystemReminderEnabled === 'true'}
          label='转发前过滤 <system-reminder> 标签（部分供应商会因此拒绝服务）'
          name='StripSystemReminderEnabled'
          onChange={handleCheckboxChange}
        />

        <div style={{ borderTop: '1px solid var(--border-color)', margin: '1.5rem 0' }}></div>

        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '1rem' }}>配置登录注册</h3>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(300px, 1fr))', gap: '0.5rem' }}>
          <Checkbox
            checked={inputs.PasswordLoginEnabled === 'true'}
            label='允许通过密码进行登录'
            name='PasswordLoginEnabled'
            onChange={handleCheckboxChange}
          />
          <Checkbox
            checked={inputs.PasswordRegisterEnabled === 'true'}
            label='允许通过密码进行注册'
            name='PasswordRegisterEnabled'
            onChange={handleCheckboxChange}
          />
          <Checkbox
            checked={inputs.EmailVerificationEnabled === 'true'}
            label='通过密码注册时需要进行邮箱验证'
            name='EmailVerificationEnabled'
            onChange={handleCheckboxChange}
          />
          <Checkbox
            checked={inputs.GitHubOAuthEnabled === 'true'}
            label='允许通过 GitHub 账户登录 & 注册'
            name='GitHubOAuthEnabled'
            onChange={handleCheckboxChange}
          />
          <Checkbox
            checked={inputs.RegisterEnabled === 'true'}
            label='允许新用户注册 (拒绝新用户)'
            name='RegisterEnabled'
            onChange={handleCheckboxChange}
          />
          <Checkbox
            checked={inputs.TurnstileCheckEnabled === 'true'}
            label='启用 Turnstile 用户校验'
            name='TurnstileCheckEnabled'
            onChange={handleCheckboxChange}
          />
        </div>
      </Card>

      <Card padding="1.5rem">
        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '0.5rem' }}>路由策略调优（Beta）</h3>
        <p style={{ fontSize: '0.875rem', color: 'var(--text-secondary)', marginBottom: '1rem' }}>
          调整路由占比计算参数。未触发健康优选时，占比贡献公式为：<code style={{ backgroundColor: 'var(--gray-200)', padding: '0.1rem 0.25rem' }}>基础系数 + 性价比系数 * 归一化评分</code>。健康优选开启后，每个渠道模型在每个整点小时初始健康值为 0，每失败 1 次健康值 -1，成功不加不减，按健康值高低决定尝试顺序。
        </p>
        <div style={{ marginBottom: '0.5rem', fontWeight: 600, color: 'var(--text-primary)' }}>性价比（金额）参数</div>
        <p style={{ fontSize: '0.8125rem', color: 'var(--text-secondary)', marginBottom: '0.75rem' }}>
          控制金额维度的占比分配，包括使用统计窗口、基础占比系数和性价比系数。
        </p>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: '1rem', marginBottom: '1rem' }}>
          <Input
            label='统计窗口（小时）'
            type='number'
            name='RoutingUsageWindowHours'
            onChange={handleInputChange}
            value={inputs.RoutingUsageWindowHours}
            min='1'
            max='720'
            step='1'
            placeholder='默认 24'
          />
          <Input
            label='基础占比系数'
            type='number'
            name='RoutingBaseWeightFactor'
            onChange={handleInputChange}
            value={inputs.RoutingBaseWeightFactor}
            min='0'
            max='10'
            step='0.1'
            placeholder='默认 0.2'
          />
          <Input
            label='性价比系数'
            type='number'
            name='RoutingValueScoreFactor'
            onChange={handleInputChange}
            value={inputs.RoutingValueScoreFactor}
            min='0'
            max='10'
            step='0.1'
            placeholder='默认 0.8'
          />
        </div>
        <div style={{ borderTop: '1px dashed var(--border-color)', margin: '1rem 0' }}></div>
        <div style={{ marginBottom: '0.5rem', fontWeight: 600, color: 'var(--text-primary)' }}>价格保护参数</div>
        <p style={{ fontSize: '0.8125rem', color: 'var(--text-secondary)', marginBottom: '0.75rem' }}>
          开启后，输入价、输出价或按次价格超过固定单价上限的路由不会参与运行时路由选择；不会修改路由的手工启用状态。
        </p>
        <div style={{ marginBottom: '0.75rem' }}>
          <Checkbox
            checked={inputs.RoutingPriceGuardEnabled === 'true'}
            label='启用高价路由保护'
            name='RoutingPriceGuardEnabled'
            onChange={handleCheckboxChange}
          />
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: '1rem', marginBottom: '1rem' }}>
          <Input
            label='价格保护单价上限'
            type='number'
            name='RoutingPriceGuardMaxUnitPrice'
            onChange={handleInputChange}
            value={inputs.RoutingPriceGuardMaxUnitPrice}
            min='0.000001'
            max='1000000'
            step='0.1'
            placeholder='默认 75'
            disabled={inputs.RoutingPriceGuardEnabled !== 'true'}
          />
        </div>

        <div style={{ borderTop: '1px dashed var(--border-color)', margin: '1rem 0' }}></div>
        <div style={{ marginBottom: '0.5rem', fontWeight: 600, color: 'var(--text-primary)' }}>路由冷却</div>
        <div style={{ marginBottom: '0.75rem' }}>
          <Checkbox
            checked={inputs.CooldownEnabled === 'true'}
            label='启用路由冷却'
            name='CooldownEnabled'
            onChange={handleCheckboxChange}
          />
        </div>
        <p style={{ fontSize: '0.8125rem', color: 'var(--text-secondary)', marginBottom: '1rem' }}>
          开启后，连续失败的路由会被临时移出候选池：5xx / 408 / 网络错误触发路由级冷却（默认 30 秒起，指数退避，最长 30 分钟）；4xx 触发令牌级冷却（默认 600 秒起，最长 2 小时，影响同令牌下全部模型）；模型不存在或无权限则标记为不可用并冷却 24 小时。冷却状态保存在进程内存中，重启后清空；关闭开关后所有路由立即恢复可选。
        </p>

        <div style={{ borderTop: '1px dashed var(--border-color)', margin: '1rem 0' }}></div>
        <div style={{ marginBottom: '0.5rem', fontWeight: 600, color: 'var(--text-primary)' }}>故障健康（Beta）参数</div>
        <div style={{ marginBottom: '0.75rem' }}>
          <Checkbox
            checked={inputs.RoutingHealthAdjustmentEnabled === 'true'}
            label='启用按健康值优先选择模型'
            name='RoutingHealthAdjustmentEnabled'
            onChange={handleCheckboxChange}
          />
        </div>
        <p style={{ fontSize: '0.8125rem', color: 'var(--text-secondary)', marginBottom: '1rem' }}>
          当前规则固定为“按本小时失败次数扣减健康值”，每到下一个整点小时自动重置为 0；这里不再提供惩罚系数、奖励系数、倍率上下限等旧参数配置。
        </p>
        <Button onClick={submitRoutingTuning} variant="secondary" disabled={loading}>保存路由策略参数</Button>
      </Card>

      <Card padding="1.5rem">
        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '0.5rem' }}>模型屏蔽列表</h3>
        <p style={{ fontSize: '0.875rem', color: 'var(--text-secondary)', marginBottom: '1rem' }}>
          屏蔽老旧或不符合预期的模型：命中的模型在重建路由表时会被直接跳过，不会进入路由列表。每行一个模式，支持 <code style={{ backgroundColor: 'var(--gray-200)', padding: '0.1rem 0.25rem' }}>*</code> 通配符，匹配不区分大小写。例如 <code style={{ backgroundColor: 'var(--gray-200)', padding: '0.1rem 0.25rem' }}>gpt-4-*</code> 屏蔽整个 gpt-4 系列，<code style={{ backgroundColor: 'var(--gray-200)', padding: '0.1rem 0.25rem' }}>*-preview</code> 屏蔽所有 preview 版本。带供应商前缀的模型（如 <code style={{ backgroundColor: 'var(--gray-200)', padding: '0.1rem 0.25rem' }}>openai/gpt-oss-20b</code>）也按去掉前缀后的名字参与匹配，因此 <code style={{ backgroundColor: 'var(--gray-200)', padding: '0.1rem 0.25rem' }}>gpt-oss*</code> 同样能屏蔽它。留空表示不过滤。屏蔽只影响路由表，不会删除模型定价数据，解除屏蔽后自动恢复。保存后会自动在后台重建全部路由。
        </p>
        <Textarea
          label='屏蔽模式（每行一个，最多 500 条）'
          placeholder={'例如：\ngpt-4-*\n*-preview\ndall-e-2'}
          value={inputs.RouteModelBlocklist}
          name='RouteModelBlocklist'
          onChange={handleInputChange}
          rows={8}
          style={{ fontFamily: 'monospace' }}
        />
        <Button onClick={submitModelBlocklist} variant="secondary" disabled={loading}>保存并重建路由</Button>
      </Card>

      <Card padding="1.5rem">
        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '0.5rem' }}>配置 SMTP</h3>
        <p style={{ fontSize: '0.875rem', color: 'var(--text-secondary)', marginBottom: '1rem' }}>用以支持系统的邮件发送</p>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(200px, 1fr))', gap: '1rem', marginBottom: '1rem' }}>
          <Input
            label='SMTP 服务器地址'
            name='SMTPServer'
            onChange={handleInputChange}
            autoComplete='new-password'
            value={inputs.SMTPServer}
            placeholder='例如：smtp.qq.com'
          />
          <Input
            label='SMTP 端口'
            name='SMTPPort'
            onChange={handleInputChange}
            autoComplete='new-password'
            value={inputs.SMTPPort}
            placeholder='默认: 587'
          />
          <Input
            label='SMTP 账户'
            name='SMTPAccount'
            onChange={handleInputChange}
            autoComplete='new-password'
            value={inputs.SMTPAccount}
            placeholder='通常是邮箱地址'
          />
          <Input
            label='SMTP 访问凭证'
            name='SMTPToken'
            onChange={handleInputChange}
            type='password'
            autoComplete='new-password'
            value={inputs.SMTPToken}
            placeholder='敏感信息'
          />
        </div>
        <Button onClick={submitSMTP} variant="secondary" disabled={loading}>保存 SMTP 设置</Button>
      </Card>

      <Card padding="1.5rem">
        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '0.5rem' }}>配置 GitHub OAuth 应用</h3>
        <p style={{ fontSize: '0.875rem', color: 'var(--text-secondary)', marginBottom: '1rem' }}>
          用以支持通过 GitHub 进行登录注册，
          <a href='https://github.com/settings/developers' target='_blank' rel="noreferrer" style={{ color: 'var(--primary-600)' }}> 点击此处 </a>
          管理你的 GitHub OAuth 应用
        </p>
        <div style={{ backgroundColor: 'var(--gray-50)', padding: '1rem', borderRadius: 'var(--radius-md)', marginBottom: '1rem', fontSize: '0.875rem' }}>
          首页地址填写 <code style={{ backgroundColor: 'var(--gray-200)', padding: '0.2rem' }}>{inputs.ServerAddress}</code>
          ，授权回调地址填写{' '}
          <code style={{ backgroundColor: 'var(--gray-200)', padding: '0.2rem' }}>{`${inputs.ServerAddress}/oauth/github`}</code>
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(240px, 1fr))', gap: '1rem', marginBottom: '1rem' }}>
          <Input
            label='GitHub 客户端 ID'
            name='GitHubClientId'
            onChange={handleInputChange}
            autoComplete='new-password'
            value={inputs.GitHubClientId}
            placeholder='输入 ID'
          />
          <Input
            label='GitHub 客户端密钥'
            name='GitHubClientSecret'
            onChange={handleInputChange}
            type='password'
            autoComplete='new-password'
            value={inputs.GitHubClientSecret}
            placeholder='敏感信息'
          />
        </div>
        <Button onClick={submitGitHubOAuth} variant="secondary" disabled={loading}>保存 GitHub OAuth 设置</Button>
      </Card>

      <Card padding="1.5rem">
        <h3 style={{ fontSize: '1.1rem', fontWeight: 'bold', marginBottom: '0.5rem' }}>配置 Turnstile</h3>
        <p style={{ fontSize: '0.875rem', color: 'var(--text-secondary)', marginBottom: '1rem' }}>
          用以支持用户校验，
          <a href='https://dash.cloudflare.com/' target='_blank' rel="noreferrer" style={{ color: 'var(--primary-600)' }}> 点击此处 </a>
          管理你的 Turnstile 站点，推荐选择隐形组件类型
        </p>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(240px, 1fr))', gap: '1rem', marginBottom: '1rem' }}>
          <Input
            label='Turnstile 站点密钥'
            name='TurnstileSiteKey'
            onChange={handleInputChange}
            autoComplete='new-password'
            value={inputs.TurnstileSiteKey}
            placeholder='输入站点密钥'
          />
          <Input
            label='Turnstile 密钥'
            name='TurnstileSecretKey'
            onChange={handleInputChange}
            type='password'
            autoComplete='new-password'
            value={inputs.TurnstileSecretKey}
            placeholder='敏感信息'
          />
        </div>
        <Button onClick={submitTurnstile} variant="secondary" disabled={loading}>保存 Turnstile 设置</Button>
      </Card>

    </div>
  );
};

export default SystemSetting;
