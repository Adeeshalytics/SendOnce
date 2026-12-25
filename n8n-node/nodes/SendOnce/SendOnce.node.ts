import type {
	IDataObject,
	IExecuteFunctions,
	IHttpRequestOptions,
	INodeExecutionData,
	INodeType,
	INodeTypeDescription,
} from 'n8n-workflow';
import { NodeConnectionTypes, NodeOperationError, sleep } from 'n8n-workflow';

const POLL_MS = 1000;
const REQUEST_TIMEOUT_MS = 30_000;

interface GatewayAction extends IDataObject {
	id: string;
	state: 'PENDING' | 'SENDING' | 'SUCCEEDED' | 'FAILED' | 'UNKNOWN';
	reason?: string;
	detail?: string;
}

export class SendOnce implements INodeType {
	description: INodeTypeDescription = {
		displayName: 'SendOnce',
		name: 'sendOnce',
		icon: { light: 'file:../../icons/sendonce.svg', dark: 'file:../../icons/sendonce.dark.svg' },
		group: ['output'],
		version: [1],
		subtitle: '={{$parameter["action"] + " via " + $parameter["provider"]}}',
		description: 'Run an external action through SendOnce, so retries do not repeat it',
		defaults: { name: 'SendOnce' },
		inputs: [NodeConnectionTypes.Main],
		outputs: [NodeConnectionTypes.Main],
		usableAsTool: true,
		credentials: [{ name: 'sendOnceApi', required: true }],
		properties: [
			{
				displayName: 'Operation',
				name: 'operation',
				type: 'options',
				noDataExpression: true,
				options: [{ name: 'Run Action', value: 'run', action: 'Run an action without repeating it' }],
				default: 'run',
			},
			{
				displayName: 'Business Key',
				name: 'key',
				type: 'string',
				required: true,
				default: '',
				placeholder: 'e.g. {{ $json.order_id }}',
				description:
					'Identifies the real-world action, such as an order ID. It must stay the same when the workflow is retried, so never use the n8n execution ID.',
			},
			{
				displayName: 'Provider',
				name: 'provider',
				type: 'string',
				required: true,
				default: 'fakepay',
				description: 'Name of a provider configured in the gateway',
			},
			{
				displayName: 'Action',
				name: 'action',
				type: 'string',
				required: true,
				default: 'charge',
				description: 'What to do. Add a purpose if one order needs several, such as charge:deposit.',
			},
			{
				displayName: 'Payload',
				name: 'payload',
				type: 'json',
				required: true,
				default: '{}',
				description: 'JSON object to send to the provider',
			},
			{
				displayName: 'Max Wait (Seconds)',
				name: 'maxWait',
				type: 'number',
				required: true,
				typeOptions: { minValue: 1 },
				default: 60,
				description: 'How long to wait for a final result before stopping with an error',
			},
		],
	};

	async execute(this: IExecuteFunctions): Promise<INodeExecutionData[][]> {
		const items = this.getInputData();
		const output: INodeExecutionData[] = [];

		for (let i = 0; i < items.length; i++) {
			try {
				const action = await runAction.call(this, i);
				output.push({ json: action, pairedItem: { item: i } });
			} catch (error) {
				if (!this.continueOnFail()) {
					throw new NodeOperationError(this.getNode(), error as Error, { itemIndex: i });
				}
				output.push({ json: { error: (error as Error).message }, pairedItem: { item: i } });
			}
		}
		return [output];
	}
}

async function runAction(this: IExecuteFunctions, i: number): Promise<GatewayAction> {
	const fail = (message: string, description?: string) =>
		new NodeOperationError(this.getNode(), message, { itemIndex: i, description });

	const key = String(this.getNodeParameter('key', i) ?? '').trim();
	if (!key) throw fail('The business key is empty', 'Use something like the order ID.');
	warnAboutExecutionId.call(this, i, key);

	const raw = this.getNodeParameter('payload', i) as string | IDataObject;
	let payload: IDataObject;
	try {
		payload = typeof raw === 'string' ? (JSON.parse(raw) as IDataObject) : raw;
	} catch {
		throw fail('The payload is not valid JSON');
	}

	const { baseUrl } = await this.getCredentials<{ baseUrl: string }>('sendOnceApi', i);
	const url = `${baseUrl.replace(/\/+$/, '')}/v1/actions`;
	const submit: IHttpRequestOptions = {
		method: 'POST',
		url,
		body: {
			provider: this.getNodeParameter('provider', i),
			action: this.getNodeParameter('action', i),
			key,
			payload,
		},
	};

	const deadline = Date.now() + (this.getNodeParameter('maxWait', i) as number) * 1000;
	let last: GatewayAction | undefined;
	for (;;) {
		// Submit until the gateway confirms it has the action, then only read it.
		// Submitting again after a lost reply is safe, because the key is the same.
		const request: IHttpRequestOptions = last ? { method: 'GET', url: `${url}/${last.id}` } : submit;
		const response = await call.call(this, request);

		if (response && response.statusCode < 500) {
			if (response.statusCode >= 400) {
				const body = response.body as { error?: string; message?: string };
				throw fail(`SendOnce refused the request: ${body?.message ?? response.statusCode}`, body?.error);
			}
			last = response.body as GatewayAction;
			if (last.state === 'SUCCEEDED') return last;
			if (last.state === 'FAILED') {
				throw fail(`The action failed: ${last.reason}`, last.detail);
			}
		}

		if (Date.now() + POLL_MS > deadline) break;
		await sleep(POLL_MS);
	}

	if (!last) {
		throw fail('Could not reach the SendOnce gateway', 'It is safe to run this again with the same key.');
	}
	if (last.state === 'UNKNOWN') {
		throw fail(
			'The result is UNKNOWN: the action may or may not have happened',
			`Do not repeat it by hand. Review action ${last.id} in the SendOnce console.`,
		);
	}
	throw fail(
		`No final result yet: the action is still ${last.state}`,
		'It is safe to run this again with the same key.',
	);
}

// Returns undefined when there was no usable reply, such as a dropped connection.
async function call(this: IExecuteFunctions, request: IHttpRequestOptions) {
	try {
		return (await this.helpers.httpRequestWithAuthentication.call(this, 'sendOnceApi', {
			...request,
			json: true,
			timeout: REQUEST_TIMEOUT_MS,
			returnFullResponse: true,
			ignoreHttpStatusErrors: true,
		})) as { statusCode: number; body: unknown };
	} catch {
		return undefined;
	}
}

function warnAboutExecutionId(this: IExecuteFunctions, i: number, key: string) {
	const expression = String(this.getNodeParameter('key', i, '', { rawExpressions: true }));
	if (!expression.includes('$execution') && key !== this.getExecutionId()) return;
	this.addExecutionHints({
		message:
			'The business key uses the n8n execution ID. It changes when the workflow runs again, so SendOnce cannot stop a repeat. Use an order ID instead.',
		location: 'outputPane',
		type: 'warning',
	});
}
