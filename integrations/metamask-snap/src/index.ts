import type { OnRpcRequestHandler } from '@metamask/snaps-sdk';
import { panel, text } from '@metamask/snaps-sdk';
import { getPublicKeyAsync, signAsync } from '@noble/ed25519';
import { sha256 } from '@noble/hashes/sha256';

const ENTROPY_SALT = 'docufank:metamask-secondary-wallet:v1';
const ADDRESS_PREFIX = 'df1';
const MAX_MESSAGE_LENGTH = 4096;

type AccountMaterial = {
  seed: Uint8Array;
  publicKey: Uint8Array;
  publicKeyHex: string;
  address: string;
};

function hexToBytes(value: string): Uint8Array {
  const normalized = value.startsWith('0x') ? value.slice(2) : value;
  if (!/^[0-9a-fA-F]+$/.test(normalized) || normalized.length % 2 !== 0) {
    throw new Error('MetaMask returned invalid wallet entropy.');
  }

  return Uint8Array.from(
    normalized.match(/.{2}/g) ?? [],
    (byte) => Number.parseInt(byte, 16),
  );
}

function bytesToHex(value: Uint8Array): string {
  return Array.from(value, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

async function getAccountMaterial(): Promise<AccountMaterial> {
  const entropy = await snap.request({
    method: 'snap_getEntropy',
    params: {
      version: 1,
      salt: ENTROPY_SALT,
    },
  });

  if (typeof entropy !== 'string') {
    throw new Error('MetaMask did not return wallet entropy.');
  }

  const seed = hexToBytes(entropy);
  if (seed.length !== 32) {
    throw new Error('MetaMask returned an unexpected entropy length.');
  }

  const publicKey = await getPublicKeyAsync(seed);
  const publicKeyHex = bytesToHex(publicKey);

  // Must match internal/wallet.AddressFromPublic:
  // SHA-256 over the lowercase hexadecimal public-key string (UTF-8),
  // followed by the "df1" prefix and the first 40 hexadecimal characters.
  const addressHash = sha256(new TextEncoder().encode(publicKeyHex));
  const address = ADDRESS_PREFIX + bytesToHex(addressHash).slice(0, 40);

  return { seed, publicKey, publicKeyHex, address };
}

export const onRpcRequest: OnRpcRequestHandler = async ({ origin, request }) => {
  switch (request.method) {
    case 'docufank_getAccount': {
      const account = await getAccountMaterial();

      return {
        network: 'docufank-v2',
        address: account.address,
        publicKey: account.publicKeyHex,
        signatureAlgorithm: 'Ed25519',
        accountType: 'metamask-derived-secondary',
      };
    }

    case 'docufank_signMessage': {
      const params = request.params as { message?: unknown } | undefined;
      const message = params?.message;

      if (typeof message !== 'string' || message.length === 0) {
        throw new Error('A non-empty message is required.');
      }
      if (message.length > MAX_MESSAGE_LENGTH) {
        throw new Error(`Message exceeds the ${MAX_MESSAGE_LENGTH}-character limit.`);
      }

      const account = await getAccountMaterial();
      const approved = await snap.request({
        method: 'snap_dialog',
        params: {
          type: 'confirmation',
          content: panel([
            text('Sign this message with your separate docufank MetaMask account?'),
            text(`Origin: ${origin}`),
            text(`Account: ${account.address}`),
            text('Message:'),
            text(message),
            text('This signature does not use your native docufank wallet.'),
          ]),
        },
      });

      if (approved !== true) {
        throw new Error('Message signing was rejected by the user.');
      }

      const signature = await signAsync(
        new TextEncoder().encode(message),
        account.seed,
      );

      return {
        address: account.address,
        publicKey: account.publicKeyHex,
        algorithm: 'Ed25519',
        message,
        signature: bytesToHex(signature),
      };
    }

    case 'docufank_getCapabilities':
      return {
        network: 'docufank-v2',
        addressPrefix: ADDRESS_PREFIX,
        signatureAlgorithm: 'Ed25519',
        capabilities: ['getAccount', 'signMessage'],
        transactionBroadcast: false,
        nativeWalletAccess: false,
        evmCompatibility: false,
      };

    default:
      throw new Error(`Unsupported docufank Snap method: ${request.method}`);
  }
};
