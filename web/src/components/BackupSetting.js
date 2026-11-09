import React, { useState } from 'react';
import { Download, Upload, AlertTriangle } from 'lucide-react';
import { API, showError, showSuccess, timestamp2string } from '../helpers';
import Button from './ui/Button';
import Card from './ui/Card';
import Modal from './ui/Modal';

const BACKUP_FORMAT_VERSION = 1;

const SECTIONS = [
  ['users', '用户'],
  ['options', '系统设置'],
  ['providers', '供应商'],
  ['provider_tokens', '上游令牌'],
  ['aggregated_tokens', '聚合令牌'],
  ['model_routes', '模型路由'],
  ['system_prompts', '系统提示词'],
  ['model_pricings', '模型定价'],
];

const countsOf = (sections) => {
  const counts = {};
  SECTIONS.forEach(([key]) => {
    counts[key] = Array.isArray(sections?.[key]) ? sections[key].length : 0;
  });
  return counts;
};

const backupFileName = () => {
  const d = new Date();
  const pad = (n) => String(n).padStart(2, '0');
  const stamp = `${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}${pad(d.getSeconds())}`;
  return `gateway-backup-${stamp}.json`;
};

const BackupSetting = () => {
  const [exporting, setExporting] = useState(false);
  const [importing, setImporting] = useState(false);
  const [pending, setPending] = useState(null);
  const [result, setResult] = useState('');

  const exportBackup = async () => {
    setExporting(true);
    setResult('');
    try {
      const res = await API.get('/api/backup/export');
      const { success, data, message } = res.data;
      if (!success) {
        showError(message || '导出失败');
        return;
      }
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = backupFileName();
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 0);
      showSuccess('全量备份已导出');
    } catch (e) {
      showError('导出失败');
    } finally {
      setExporting(false);
    }
  };

  const pickFile = () => {
    setResult('');
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = '.json,application/json';
    input.onchange = async (e) => {
      const file = e.target.files?.[0];
      if (!file) return;
      let payload;
      try {
        payload = JSON.parse(await file.text());
      } catch (err) {
        showError('JSON 解析失败：' + err.message);
        return;
      }
      if (!payload || !payload.sections || payload.format_version !== BACKUP_FORMAT_VERSION) {
        showError('不是有效的全量备份文件，或备份格式版本不兼容');
        return;
      }
      const counts = countsOf(payload.sections);
      if (counts.users === 0) {
        showError('备份中没有用户数据，恢复后将无法登录，已拒绝导入');
        return;
      }
      setPending({ payload, counts, filename: file.name });
    };
    input.click();
  };

  const confirmImport = async () => {
    if (!pending) return;
    setImporting(true);
    try {
      const res = await API.post('/api/backup/import', pending.payload);
      const { success, message } = res.data;
      if (success) {
        showSuccess('恢复完成');
        setResult(message || '恢复完成，建议刷新页面。');
      } else {
        showError(message || '恢复失败');
        setResult('');
      }
    } catch (e) {
      showError('恢复失败：' + (e?.message || '未知错误'));
      setResult('');
    } finally {
      setImporting(false);
      setPending(null);
    }
  };

  const warningBox = (text) => (
    <div
      style={{
        display: 'flex',
        gap: '0.5rem',
        alignItems: 'flex-start',
        padding: '0.75rem 1rem',
        marginBottom: '1rem',
        borderRadius: 'var(--radius-md)',
        backgroundColor: 'var(--gray-50)',
        border: '1px solid var(--border-color)',
        color: 'var(--text-secondary)',
        fontSize: '0.875rem',
        lineHeight: 1.6,
      }}
    >
      <AlertTriangle size={16} style={{ flexShrink: 0, marginTop: '0.2rem', color: 'var(--error)' }} />
      <span>{text}</span>
    </div>
  );

  return (
    <>
      <Card title="导出全量备份">
        <p style={{ color: 'var(--text-secondary)', lineHeight: 1.7, marginBottom: '1rem' }}>
          导出用户、系统设置、供应商、上游令牌、聚合令牌、模型路由、系统提示词、模型定价共 8 类配置，
          包含它们之间的 ID 绑定关系。运行数据（调用日志、LLM Trace）与磁盘文件（CPA 配置及认证文件、
          TLS 私钥、SESSION_SECRET、上传文件）不在备份范围内。
        </p>
        {warningBox('备份文件包含明文凭据：用户 API Token、供应商 AccessToken/ApiKey、上游 SK 与 RefreshToken、聚合令牌 Key，以及设置中的各类 Secret。请妥善保管，勿外传或提交到仓库。')}
        <Button variant="outline" icon={Download} onClick={exportBackup} loading={exporting} disabled={exporting}>
          导出全量备份
        </Button>
      </Card>

      <Card title="导入恢复">
        <p style={{ color: 'var(--text-secondary)', lineHeight: 1.7, marginBottom: '1rem' }}>
          从备份文件恢复配置。整个过程在一个数据库事务中完成，任一步失败都会整体回滚；成功后需刷新页面，
          若备份中的 root 密码与当前不同，请重新登录。
        </p>
        {warningBox('恢复会先清空上述 8 类配置的全部现有数据，再按备份原样写回。备份之后新增的用户、供应商、令牌等都会丢失，且不可撤销。请先导出当前配置留档。')}
        <Button variant="danger" icon={Upload} onClick={pickFile} loading={importing} disabled={importing}>
          选择备份文件并恢复
        </Button>
        {result && (
          <div style={{ marginTop: '1rem', color: 'var(--text-secondary)', lineHeight: 1.7, fontSize: '0.9rem' }}>
            {result}
          </div>
        )}
      </Card>

      <Modal
        isOpen={!!pending}
        onClose={() => !importing && setPending(null)}
        title="确认恢复全量配置"
        actions={
          <>
            <Button variant="secondary" onClick={() => setPending(null)} disabled={importing}>取消</Button>
            <Button variant="danger" onClick={confirmImport} loading={importing} disabled={importing}>确认恢复</Button>
          </>
        }
      >
        <p style={{ marginBottom: '0.75rem', lineHeight: 1.7 }}>
          即将用 <strong>{pending?.filename}</strong> 覆盖当前全部配置，此操作不可撤销。
        </p>
        <p style={{ color: 'var(--text-secondary)', marginBottom: '0.75rem' }}>
          备份版本：{pending?.payload?.format_version}，
          {pending?.payload?.exported_at ? `导出时间：${timestamp2string(pending.payload.exported_at)}，` : ''}
          程序版本：{pending?.payload?.app_version || '未知'}
        </p>
        <div style={{ borderTop: '1px solid var(--border-color)', paddingTop: '0.75rem' }}>
          {SECTIONS.map(([key, label]) => (
            <div key={key} style={{ display: 'flex', justifyContent: 'space-between', padding: '0.2rem 0', fontSize: '0.9rem' }}>
              <span style={{ color: 'var(--text-secondary)' }}>{label}</span>
              <span>{pending?.counts?.[key] ?? 0} 条</span>
            </div>
          ))}
        </div>
      </Modal>
    </>
  );
};

export default BackupSetting;
