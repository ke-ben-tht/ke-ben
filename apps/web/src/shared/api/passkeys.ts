import { ApiError, apiClient } from './client';

export function supportsPasskeys(): boolean {
    return typeof window !== 'undefined' && window.isSecureContext &&
        typeof PublicKeyCredential !== 'undefined' && Boolean(navigator.credentials);
}

function fromBase64url(value: string): Uint8Array<ArrayBuffer> {
    const base64 = value.replace(/-/g, '+').replace(/_/g, '/');
    return Uint8Array.from(atob(base64), (character) => character.charCodeAt(0));
}

function toBase64url(value: ArrayBuffer): string {
    const binary = Array.from(new Uint8Array(value), (byte) => String.fromCharCode(byte)).join('');
    return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function descriptor(value: PublicKeyCredentialDescriptorJSON): PublicKeyCredentialDescriptor {
    return { id: fromBase64url(value.id), type: 'public-key', transports: value.transports as AuthenticatorTransport[] };
}

function serializeCredential(credential: Credential | null): object {
    if (!(credential instanceof PublicKeyCredential)) {
        throw new Error('Không nhận được thông tin xác thực passkey.');
    }
    if (typeof credential.toJSON === 'function') return credential.toJSON();

    const response = credential.response;
    const clientDataJSON = toBase64url(response.clientDataJSON);
    return {
        id: credential.id,
        rawId: toBase64url(credential.rawId),
        type: credential.type,
        authenticatorAttachment: credential.authenticatorAttachment,
        clientExtensionResults: credential.getClientExtensionResults(),
        response: response instanceof AuthenticatorAttestationResponse ? {
            clientDataJSON,
            attestationObject: toBase64url(response.attestationObject),
            transports: response.getTransports?.(),
        } : serializeAssertion(response as AuthenticatorAssertionResponse, clientDataJSON),
    };
}

function serializeAssertion(response: AuthenticatorAssertionResponse, clientDataJSON: string) {
    return {
        clientDataJSON,
        authenticatorData: toBase64url(response.authenticatorData),
        signature: toBase64url(response.signature),
        userHandle: response.userHandle ? toBase64url(response.userHandle) : null,
    };
}

export async function registerPasskey(passcode: string, signal: AbortSignal): Promise<boolean> {
    try {
        const { id, options: { publicKey: options } } =
            await apiClient.beginPasskey<PublicKeyCredentialCreationOptionsJSON>('register', signal, passcode);
        const publicKey: PublicKeyCredentialCreationOptions = typeof PublicKeyCredential.parseCreationOptionsFromJSON === 'function'
            ? PublicKeyCredential.parseCreationOptionsFromJSON(options)
            : {
                rp: options.rp,
                user: { ...options.user, id: fromBase64url(options.user.id) },
                challenge: fromBase64url(options.challenge),
                pubKeyCredParams: options.pubKeyCredParams,
                excludeCredentials: options.excludeCredentials?.map(descriptor),
                authenticatorSelection: options.authenticatorSelection,
                timeout: options.timeout,
                attestation: 'none',
            };
        const credential = serializeCredential(await navigator.credentials.create({ publicKey, signal }));
        return (await apiClient.finishPasskey('register', id, credential, signal)).valid;
    } catch (error) {
        if (error instanceof ApiError && error.status === 422) return false;
        throw error;
    }
}

export async function unlockWithPasskey(signal: AbortSignal): Promise<boolean> {
    const { id, options: { publicKey: options } } =
        await apiClient.beginPasskey<PublicKeyCredentialRequestOptionsJSON>('unlock', signal);
    const publicKey: PublicKeyCredentialRequestOptions = typeof PublicKeyCredential.parseRequestOptionsFromJSON === 'function'
        ? PublicKeyCredential.parseRequestOptionsFromJSON(options)
        : {
            challenge: fromBase64url(options.challenge),
            rpId: options.rpId,
            allowCredentials: options.allowCredentials?.map(descriptor),
            userVerification: 'required',
            timeout: options.timeout,
        };
    const credential = serializeCredential(await navigator.credentials.get({ publicKey, signal }));
    return (await apiClient.finishPasskey('unlock', id, credential, signal)).valid;
}

export async function revokePasskeys(passcode: string, signal: AbortSignal): Promise<boolean> {
    try {
        await apiClient.deletePasskeys(passcode, signal);
        return true;
    } catch (error) {
        if (error instanceof ApiError && error.status === 422) {
            return false;
        }
        throw error;
    }
}

export function passkeyErrorMessage(error: unknown): string {
    if (error instanceof DOMException) {
        if (error.name === 'NotAllowedError' || error.name === 'AbortError') {
            return 'Chưa hoàn tất xác thực passkey. Bạn có thể thử lại hoặc dùng mã 4 số.';
        }
        if (error.name === 'InvalidStateError') return 'Passkey trên thiết bị này đã được thiết lập.';
    }
    if (error instanceof ApiError) {
        if (error.status === 404) return 'Chưa có passkey. Bạn có thể thiết lập trong Cài đặt → Bảo mật.';
        if (error.status === 403) return 'Passkey chưa khả dụng trên trang này.';
        if (error.status === 409) {
            if (error.serverMessage.toLowerCase().includes('passkey limit reached')) {
                return error.message;
            }
            return 'Không hoàn tất được thao tác với passkey. Hãy thử lại.';
        }
        if (error.status === 422) return error.message;
        if (error.status === 429) return error.message;
    }
    return 'Không xác thực được bằng passkey. Hãy thử lại hoặc dùng mã 4 số.';
}
