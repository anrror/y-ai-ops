// 统一 REST 客户端。后端契约：{ ok:true, data } 或 { ok:false, error }。
const BASE = '/api/v1'

async function request(method, path, body) {
  const opts = {
    method,
    headers: { 'Content-Type': 'application/json' }
  }
  if (body !== undefined) {
    opts.body = JSON.stringify(body)
  }
  const res = await fetch(`${BASE}${path}`, opts)
  let payload
  try {
    payload = await res.json()
  } catch {
    throw new Error(`响应解析失败（HTTP ${res.status}）`)
  }
  if (!res.ok) {
    throw new Error(payload && payload.error ? payload.error : `请求失败（HTTP ${res.status}）`)
  }
  if (payload && payload.ok === false) {
    throw new Error(payload.error || '未知错误')
  }
  return payload ? payload.data : null
}

export const api = {
  getDatasources: () => request('GET', '/datasources'),
  createDatasource: (body) => request('POST', '/datasources', body),
  deleteDatasource: (name) => request('DELETE', `/datasources/${encodeURIComponent(name)}`),
  getAudit: () => request('GET', '/audit'),
  getAlignments: (status) => request('GET', `/alignments?status=${status}`),
  confirmAlignment: (body) => request('POST', '/alignments/confirm', body),
  getEnrichments: () => request('GET', '/enrichments'),
  feedbackEnrichment: (body) => request('POST', '/enrichments/feedback', body),
  getSessions: () => request('GET', '/sessions'),
  getTasks: () => request('GET', '/tasks')
}
