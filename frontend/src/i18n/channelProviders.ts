export const channelProviderMessages = {
  'zh-CN': {
    azureApiVersion: 'Azure 默认 API 版本',
    azureApiVersionHint:
      '例如 2024-06-01 或 2025-01-01-preview，留空使用上游默认。',
    azureResponsesVersion: 'Azure Responses API 版本',
    azureResponsesVersionHint:
      '仅用于 Responses 接口，例如 preview 或 2025-04-01-preview。',
    awsApiType: 'AWS 接口',
    awsKeyType: 'AWS 凭证类型',
    awsAccessKey: 'Access Key / Secret Access Key',
    invokeModel: 'InvokeModel（默认）',
    mantle: 'Mantle Messages',
    awsHint:
      'Mantle 支持 Claude Messages、流式输出和顶层缓存控制。Amazon Nova 使用 InvokeModel。',
    awsCredentials:
      '凭证格式：APIKey{separator}Region 或 AccessKey{separator}SecretAccessKey{separator}Region。',
    vertexKeyType: 'Vertex 凭证类型',
    vertexApiVersion: 'Vertex API 版本',
    vertexApiDefault: '默认（v1）',
    vertexApiVersionHint:
      '仅影响 Gemini 和 Imagen 接口；Claude 和开源模型接口不受影响。',
    serviceAccount: '服务账号 JSON',
    apiKey: 'API Key',
    projectId: 'Vertex 项目 ID（可选）',
    projectHint:
      '标准 Vertex API 填写项目 ID；Express 模式留空。服务账号使用 JSON 中的项目。',
    region: 'Vertex 区域',
    regionHint:
      '后端要求包含 "default" 字段的 JSON 对象，例如 {\'{\'}"default": "us-central1"{\'}\'}。',
    regionJsonWarning:
      '当前输入不是包含 "default" 字段的 JSON 对象，后端可能会拒绝保存。',
    regionWrapJson: '包装为默认区域 JSON',
    regionRequired: '请填写 Vertex 区域。',
  },
  en: {
    azureApiVersion: 'Azure default API version',
    azureApiVersionHint:
      'For example 2024-06-01 or 2025-01-01-preview; leave empty for default.',
    azureResponsesVersion: 'Azure Responses API version',
    azureResponsesVersionHint:
      'Used for the Responses API only, e.g. preview or 2025-04-01-preview.',
    awsApiType: 'AWS API',
    awsKeyType: 'AWS credential type',
    awsAccessKey: 'Access Key / Secret Access Key',
    invokeModel: 'InvokeModel (default)',
    mantle: 'Mantle Messages',
    awsHint:
      'Mantle supports Claude Messages, streaming and top-level cache control. Use InvokeModel for Amazon Nova.',
    awsCredentials:
      'Credentials: APIKey{separator}Region or AccessKey{separator}SecretAccessKey{separator}Region.',
    vertexKeyType: 'Vertex credential type',
    vertexApiVersion: 'Vertex API version',
    vertexApiDefault: 'Default (v1)',
    vertexApiVersionHint:
      'Applies to Gemini and Imagen only; Claude and open-source model endpoints are unchanged.',
    serviceAccount: 'Service account JSON',
    apiKey: 'API Key',
    projectId: 'Vertex project ID (optional)',
    projectHint:
      'Enter the project for the standard Vertex API; leave empty for express mode. Service accounts use the project in their JSON.',
    region: 'Vertex region',
    regionHint:
      'Backend expects a JSON object with a "default" field, e.g. {\'{\'}"default": "us-central1"{\'}\'}.',
    regionJsonWarning:
      'Current value is not a JSON object with a "default" field and may be rejected by the backend.',
    regionWrapJson: 'Wrap as default region JSON',
    regionRequired: 'Enter a Vertex region.',
  },
}
