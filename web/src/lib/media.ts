/** Holds attachments this device has shown. Signing out deletes it. The service worker uses the same name. */
export const MEDIA_CACHE = 'notes-media'

const FORMATS = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus', 'audio/webm']

export const recordingFormat = () =>
  typeof MediaRecorder === 'undefined' ? undefined : FORMATS.find((f) => MediaRecorder.isTypeSupported(f))

export const canRecord = () => !!navigator.mediaDevices?.getUserMedia && recordingFormat() !== undefined
