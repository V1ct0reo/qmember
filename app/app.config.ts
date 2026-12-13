import type { ExpoConfig } from 'expo/config';

// Qmember Android app config (ADR 0021). The Android project is generated from this file
// (`npx expo prebuild`) and is never committed.
//
// No EAS project, no owner, no expo-updates yet (OTA arrives in M2), no analytics,
// crash-reporting or telemetry SDK (ADR 0013, kept by ADR 0021).

/**
 * The permission ceiling, ADR 0021 "Native capabilities, and the permission ceiling".
 * scripts/check-permissions.mjs keeps its own copy of the ADR table and fails on any
 * difference, so changing this list means changing the ADR and the check too.
 */
const PERMISSIONS: string[] = [
  // Record video (expo-camera or vision-camera), scan a printed code (ADR 0020 §6).
  'android.permission.CAMERA',
  // Record video and audio.
  'android.permission.RECORD_AUDIO',
  // expo-audio's background recording: the microphone foreground service for long recordings.
  'android.permission.FOREGROUND_SERVICE_MICROPHONE',
  // qmember-upload: user-initiated data transfer job (Android 14+), WorkManager with a
  // dataSync foreground service (Android 10 to 13), and its notification.
  'android.permission.RUN_USER_INITIATED_JOBS',
  'android.permission.FOREGROUND_SERVICE',
  'android.permission.FOREGROUND_SERVICE_DATA_SYNC',
  'android.permission.POST_NOTIFICATIONS',
  // The in-app APK updater (PackageInstaller session).
  'android.permission.REQUEST_INSTALL_PACKAGES',
  // NOT in the ADR 0021 table, which lists native capabilities only. Without it the app
  // can't reach the server or, in development, Metro. Reported as a gap in the ADR's table.
  'android.permission.INTERNET',
];

/**
 * Everything Expo, its template and our libraries would add beyond the ceiling, plus the
 * permission families ADR 0021 rules out by name. Each becomes
 * `<uses-permission tools:node="remove">` in the generated manifest, which strips it from
 * library manifests at Gradle's manifest merge. check-permissions.mjs fails if a library
 * manifest declares a permission that is neither in the ceiling nor listed here.
 */
const BLOCKED_PERMISSIONS: string[] = [
  // Storage and media: none at all; the pickers grant per-file access (ADR 0021).
  // READ/WRITE_EXTERNAL_STORAGE come from Expo's template and expo-file-system.
  'android.permission.READ_EXTERNAL_STORAGE',
  'android.permission.WRITE_EXTERNAL_STORAGE',
  'android.permission.MANAGE_EXTERNAL_STORAGE',
  'android.permission.READ_MEDIA_IMAGES',
  'android.permission.READ_MEDIA_VIDEO',
  'android.permission.READ_MEDIA_AUDIO',
  'android.permission.READ_MEDIA_VISUAL_USER_SELECTED',
  'android.permission.ACCESS_MEDIA_LOCATION',
  // No location, no contacts (ADR 0021), no accounts or phone state.
  'android.permission.ACCESS_FINE_LOCATION',
  'android.permission.ACCESS_COARSE_LOCATION',
  'android.permission.ACCESS_BACKGROUND_LOCATION',
  'android.permission.READ_CONTACTS',
  'android.permission.WRITE_CONTACTS',
  'android.permission.GET_ACCOUNTS',
  'android.permission.READ_PHONE_STATE',
  // Expo's template manifest.
  'android.permission.SYSTEM_ALERT_WINDOW',
  'android.permission.VIBRATE',
  // expo-audio's library manifest (and its config plugin, once listed).
  'android.permission.MODIFY_AUDIO_SETTINGS',
  // Background media playback (expo-audio and expo-video options; switched off below).
  'android.permission.FOREGROUND_SERVICE_MEDIA_PLAYBACK',
  // Biometric-protected secure-store items: not used.
  'android.permission.USE_BIOMETRIC',
  'android.permission.USE_FINGERPRINT',
  // Advertising ID: never.
  'com.google.android.gms.permission.AD_ID',
  // Not in the ceiling. WorkManager (the upload module, later) merges all three, and the
  // unmetered-by-default rule (ADR 0016) needs ACCESS_NETWORK_STATE for network constraints.
  // Blocked until the ADR 0021 table says otherwise: amend the table before the upload
  // module lands, or the module's network constraints will fail at runtime.
  'android.permission.ACCESS_NETWORK_STATE',
  'android.permission.WAKE_LOCK',
  'android.permission.RECEIVE_BOOT_COMPLETED',
];

const config: ExpoConfig = {
  name: 'Qmember',
  slug: 'qmember',
  version: '0.1.0',
  platforms: ['android'],
  orientation: 'portrait',
  userInterfaceStyle: 'light',
  android: {
    package: 'io.github.v1ct0reo.qmember',
    versionCode: 1,
    permissions: PERMISSIONS,
    blockedPermissions: BLOCKED_PERMISSIONS,
    // The app holds no unique state (ADR 0021), and Keystore-encrypted secure-store values
    // can't be decrypted after a restore anyway. Re-pairing is the recovery path.
    allowBackup: false,
    predictiveBackGestureEnabled: false,
  },
  plugins: [
    // minSdk 29 (OQ #11, kept by ADR 0021). Cleartext is not switched on here: release builds
    // keep Android's default (no cleartext); debug builds allow it via the generated debug
    // manifest, and src/api/url.ts limits it to the one configured host.
    ['expo-build-properties', { android: { minSdkVersion: 29 } }],
    'expo-secure-store',
    ['expo-video', { supportsBackgroundPlayback: false, supportsPictureInPicture: false }],
    // expo-audio's config plugin is deliberately not listed yet. Playback doesn't need it; it
    // only manages permissions and services, it always adds MODIFY_AUDIO_SETTINGS (outside
    // the ceiling), and it defaults to a background-playback service. Add it with recording,
    // with explicit options:
    //   ['expo-audio', { recordAudioAndroid: true, enableBackgroundPlayback: false,
    //                    enableBackgroundRecording: true }]
  ],
};

export default config;
