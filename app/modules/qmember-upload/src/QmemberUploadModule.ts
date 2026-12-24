import { requireOptionalNativeModule } from 'expo';

import type { QmemberUploadModuleType } from './QmemberUpload.types';

/** The native module isn't in this binary (Expo Go, Jest, or a build without it). */
export const ERR_UPLOAD_MODULE_UNAVAILABLE = 'ERR_UPLOAD_MODULE_UNAVAILABLE';

export class UploadModuleError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(message);
    this.name = 'UploadModuleError';
    this.code = code;
  }
}

const native = requireOptionalNativeModule<QmemberUploadModuleType>('QmemberUpload');

/** True when the native module is linked into this binary. */
export const isUploadModuleAvailable: boolean = native !== null;

function unavailable(name: string): Promise<never> {
  return Promise.reject(
    new UploadModuleError(ERR_UPLOAD_MODULE_UNAVAILABLE, `QmemberUpload.${name}: the native module is not in this build.`),
  );
}

const fallback: QmemberUploadModuleType = {
  configure: () => unavailable('configure'),
  pickFile: () => unavailable('pickFile'),
  pickFiles: () => unavailable('pickFiles'),
  recordVideo: () => unavailable('recordVideo'),
  takePhoto: () => unavailable('takePhoto'),
  importRecording: () => unavailable('importRecording'),
  enqueueUpload: () => unavailable('enqueueUpload'),
  getUploadStatus: () => unavailable('getUploadStatus'),
  listUploads: () => unavailable('listUploads'),
  cancelUpload: () => unavailable('cancelUpload'),
  allowMeteredUpload: () => unavailable('allowMeteredUpload'),
  retryUpload: () => unavailable('retryUpload'),
  removeUpload: () => unavailable('removeUpload'),
  setUploadText: () => unavailable('setUploadText'),
  pointsPerMm: () => unavailable('pointsPerMm'),
  holdFeedback: () => unavailable('holdFeedback'),
  printHtml: () => unavailable('printHtml'),
  resume: () => unavailable('resume'),
};

const QmemberUpload: QmemberUploadModuleType = native ?? fallback;

export default QmemberUpload;
