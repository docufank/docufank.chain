import './style.css';

declare global {
  interface Window {
    ethereum?: {
      request(args: { method: string; params?: Record<string, unknown> }): Promise<unknown>;
    };
  }
}

const SNAP_ID = 'local:http://localhost:8081';
const statusNode = document.querySelector<HTMLSpanElement>('#status')!;
const addressNode = document.querySelector<HTMLElement>('#address')!;
const publicKeyNode = document.querySelector<HTMLElement>('#public-key')!;
const connectButton = document.querySelector<HTMLButtonElement>('#connect')!;
const signButton = document.querySelector<HTMLButtonElement>('#sign')!;
const messageInput = document.querySelector<HTMLTextAreaElement>('#message')!;
const signatureInput = document.querySelector<HTMLTextAreaElement>('#signature')!;

type SnapAccount = {
  address: string;
  publicKey: string;
  network: string;
};

function setStatus(message: string, connected = false): void {
  statusNode.textContent = message;
  statusNode.dataset.connected = String(connected);
}

async function invokeSnap<T>(method: string, params: Record<string, unknown> = {}): Promise<T> {
  if (!window.ethereum) {
    throw new Error('MetaMask was not detected. Install MetaMask Flask for local Snap development.');
  }

  return await window.ethereum.request({
    method: 'wallet_invokeSnap',
    params: {
      snapId: SNAP_ID,
      request: { method, params },
    },
  }) as T;
}

async function connect(): Promise<void> {
  connectButton.disabled = true;
  setStatus('Waiting for MetaMask approval…');

  try {
    await window.ethereum?.request({
      method: 'wallet_requestSnaps',
      params: { [SNAP_ID]: {} },
    });

    const account = await invokeSnap<SnapAccount>('docufank_getAccount');
    addressNode.textContent = account.address;
    publicKeyNode.textContent = account.publicKey;
    signButton.disabled = false;
    setStatus(`Connected · ${account.network}`, true);
  } catch (error) {
    setStatus(error instanceof Error ? error.message : String(error));
  } finally {
    connectButton.disabled = false;
  }
}

async function signMessage(): Promise<void> {
  signButton.disabled = true;
  signatureInput.value = '';

  try {
    const result = await invokeSnap<{ signature: string }>(
      'docufank_signMessage',
      { message: messageInput.value },
    );
    signatureInput.value = result.signature;
  } catch (error) {
    setStatus(error instanceof Error ? error.message : String(error));
  } finally {
    signButton.disabled = false;
  }
}

connectButton.addEventListener('click', () => void connect());
signButton.addEventListener('click', () => void signMessage());
