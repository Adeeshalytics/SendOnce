import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createRequire } from 'node:module';

const { SendOnce } = createRequire(import.meta.url)('../dist/nodes/SendOnce/SendOnce.node.js');

// Runs the node with a fake n8n. replies are returned in order; an Error means
// the connection failed.
async function run(replies, params = {}, { continueOnFail = false } = {}) {
	const values = { key: 'order-1', provider: 'fakepay', action: 'charge', payload: '{"a":1}', maxWait: 3, ...params };
	const requests = [];
	const hints = [];
	const fake = {
		getInputData: () => [{ json: {} }],
		getNode: () => ({ name: 'SendOnce', type: 'sendOnce' }),
		getNodeParameter: (name, _i, _fallback, options) => (options?.rawExpressions ? (values.rawKey ?? values.key) : values[name]),
		getCredentials: async () => ({ baseUrl: 'http://gateway/', token: 't' }),
		getExecutionId: () => '77',
		continueOnFail: () => continueOnFail,
		addExecutionHints: (h) => hints.push(h),
		helpers: {
			httpRequestWithAuthentication: async (_name, request) => {
				requests.push(request);
				const reply = replies[Math.min(requests.length - 1, replies.length - 1)];
				if (reply instanceof Error) throw reply;
				return reply;
			},
		},
	};
	let output, error;
	try { output = (await new SendOnce().execute.call(fake))[0]; } catch (e) { error = e; }
	return { output, error, requests, hints };
}

const reply = (statusCode, state, extra = {}) => ({ statusCode, body: { id: 'abc', state, ...extra } });

test('returns the action when it succeeded', async () => {
	const r = await run([reply(200, 'SUCCEEDED')]);
	assert.equal(r.output[0].json.state, 'SUCCEEDED');
	assert.equal(r.requests.length, 1);
});

test('202 is not success: it polls with GET until there is a result', async () => {
	const r = await run([reply(202, 'SENDING'), reply(202, 'UNKNOWN'), reply(200, 'SUCCEEDED')]);
	assert.equal(r.output[0].json.state, 'SUCCEEDED');
	assert.deepEqual(r.requests.map((q) => q.method), ['POST', 'GET', 'GET']);
	assert.equal(r.requests[1].url, 'http://gateway/v1/actions/abc');
});

test('stops with a clear error when the result stays UNKNOWN', async () => {
	const r = await run([reply(202, 'UNKNOWN')], { maxWait: 1 });
	assert.match(r.error.message, /UNKNOWN/);
	assert.match(r.error.description, /abc/);
});

test('stops when the action failed', async () => {
	const r = await run([reply(200, 'FAILED', { reason: 'REJECTED' })]);
	assert.match(r.error.message, /REJECTED/);
});

test('submits again with the same key when the connection drops', async () => {
	const r = await run([new Error('socket hang up'), reply(200, 'SUCCEEDED')]);
	assert.equal(r.output[0].json.state, 'SUCCEEDED');
	assert.deepEqual(r.requests.map((q) => q.body.key), ['order-1', 'order-1']);
});

test('shows a refusal from the gateway at once', async () => {
	const r = await run([{ statusCode: 409, body: { error: 'payload_conflict', message: 'different payload' } }]);
	assert.match(r.error.message, /different payload/);
	assert.equal(r.requests.length, 1);
});

test('rejects an empty key without calling the gateway', async () => {
	const r = await run([reply(200, 'SUCCEEDED')], { key: '  ' });
	assert.match(r.error.message, /empty/);
	assert.equal(r.requests.length, 0);
});

test('warns when the key is an execution ID', async () => {
	assert.equal((await run([reply(200, 'SUCCEEDED')], { key: '77' })).hints.length, 1);
	assert.equal((await run([reply(200, 'SUCCEEDED')], { key: 'a-77', rawKey: '=a-{{ $execution.id }}' })).hints.length, 1);
	assert.equal((await run([reply(200, 'SUCCEEDED')])).hints.length, 0);
});

test('continue on fail reports the error as data', async () => {
	const r = await run([reply(200, 'FAILED', { reason: 'REJECTED' })], {}, { continueOnFail: true });
	assert.match(r.output[0].json.error, /REJECTED/);
});
