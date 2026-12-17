// Exercise both TypeScript SDK defaults against the isolated acceptance gateway.
const assert = require('node:assert/strict');
const port = Number(process.argv[2]);
assert(Number.isInteger(port) && port > 0 && port <= 65535);
const baseURL = 'http://127.0.0.1:' + port;

async function check(name, version) {
  const { Anthropic } = require(name);
  const client = new Anthropic({
    apiKey: 'legacy-api', baseURL, maxRetries: 0, timeout: 10000,
    fetch(url, init) {
      assert.equal(String(url), baseURL + '/v1/messages');
      const h = new Headers(init.headers);
      assert.equal(h.get('anthropic-version'), version);
      const legacy = version === '2023-06-01';
      assert.equal(h.get('x-api-key'), legacy ? 'legacy-api' : null);
      assert.equal(h.get('authorization'), legacy ? null : 'Bearer legacy-api');
      return fetch(url, { ...init, redirect: 'error' });
    },
  });
  const request = {
    model: 'global:mock-model', max_tokens: 32,
    messages: [{ role: 'user', content: 'hello' }],
  };
  const reply = await client.messages.create(request);
  assert.equal(reply.content[0].text, 'mock-runtime-ok');
  const streamed = await client.messages.stream(request).finalMessage();
  assert.equal(streamed.content[0].text, 'mock-runtime-ok');
  const toolRequest = { ...request, tools: [{ name: 'check', input_schema: { type: 'object' } }] };
  const toolReply = await client.messages.stream(toolRequest).finalMessage();
  assert.equal(toolReply.stop_reason, 'tool_use');
  const tool = toolReply.content.find(block => block.type === 'tool_use');
  assert.equal(tool.id, 'call_fixture');
  assert.deepEqual(tool.input, { q: 'hi' });
  console.log(name, version, 'JSON, SSE and tools: PASS');
}

async function main() {
  for (const key of Object.keys(process.env)) {
    if (key.startsWith('ANTHROPIC_')) delete process.env[key];
  }
  await check('anthropic-old', '2023-06-01');
  await check('anthropic-new', '2026-10-21');
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
