import type {
	IAuthenticateGeneric,
	Icon,
	ICredentialTestRequest,
	ICredentialType,
	INodeProperties,
} from 'n8n-workflow';

export class SendOnceApi implements ICredentialType {
	name = 'sendOnceApi';

	displayName = 'SendOnce API';

	icon: Icon = { light: 'file:../icons/sendonce.svg', dark: 'file:../icons/sendonce.dark.svg' };

	documentationUrl = 'https://github.com/Adeeshalytics/SendOnce/tree/main/n8n-node#credentials';

	properties: INodeProperties[] = [
		{
			displayName: 'Gateway URL',
			name: 'baseUrl',
			type: 'string',
			default: '',
			placeholder: 'http://gateway:8090',
			description: 'Address of your SendOnce gateway, as seen from n8n',
		},
		{
			displayName: 'Token',
			name: 'token',
			type: 'string',
			typeOptions: { password: true },
			default: '',
		},
	];

	authenticate: IAuthenticateGeneric = {
		type: 'generic',
		properties: { headers: { Authorization: '=Bearer {{$credentials.token}}' } },
	};

	test: ICredentialTestRequest = {
		request: { baseURL: '={{$credentials.baseUrl}}', url: '/v1/me' },
	};
}
