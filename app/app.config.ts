import type { ExpoConfig } from 'expo/config';
import { AndroidConfig, withAndroidColors, withAndroidStyles } from 'expo/config-plugins';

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
  // Network access: the server and, in development, Metro.
  'android.permission.INTERNET',
  // Network state: the upload module's unmetered-by-default constraint (ADR 0016) needs it.
  'android.permission.ACCESS_NETWORK_STATE',
  // qmember-upload (ADR 0023 §9, approved by the owner 2026-12-14): WorkManager, the Android
  // 10 to 13 path, holds a wake lock while it runs, and a persisted job (the queue on every
  // Android version) is rescheduled after a reboot.
  'android.permission.WAKE_LOCK',
  'android.permission.RECEIVE_BOOT_COMPLETED',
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
];

/**
 * Build profile, read at prebuild and at Gradle build time (ADR 0021 "Build types", amended
 * 2026-12-13). Unset or `production`: production settings. `dev`: the M1 test APK that CI
 * builds for every pull request (.github/workflows/app-build.yml). It is release-mode with
 * the JS bundled, so it runs without Metro. It has its own application ID and name, so it
 * never replaces, or is replaced by, another build type. Plain HTTP is allowed at the
 * network layer and limited in JS (src/api/url.ts) to the one server address the user
 * entered, exactly as in debug builds.
 */
const PROFILE_ENV = process.env.QMEMBER_BUILD_PROFILE ?? 'production';
if (PROFILE_ENV !== 'dev' && PROFILE_ENV !== 'production') {
  throw new Error(`QMEMBER_BUILD_PROFILE must be "dev" or "production", not "${PROFILE_ENV}"`);
}
const IS_DEV_PROFILE = PROFILE_ENV === 'dev';

const SHARED_TYPES = [
  'image/*',
  'video/*',
  'audio/*',
  'text/plain',
  'application/pdf',
  'application/vnd.oasis.opendocument.text',
  'application/vnd.oasis.opendocument.spreadsheet',
  'application/vnd.oasis.opendocument.presentation',
  'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  'application/vnd.openxmlformats-officedocument.presentationml.presentation',
];

const config: ExpoConfig = {
  name: IS_DEV_PROFILE ? 'Qmember Dev' : 'Qmember',
  slug: 'qmember',
  version: '0.4.2',
  platforms: ['android'],
  // Invite links open the app (ADR 0023 §2): `<scheme>://join?server=…&invite=…`. The server's
  // `invite_app_scheme` must match; its default is `qmember-dev`. The app handles only `join`
  // and always asks before joining (src/screens/JoinScreen.tsx).
  scheme: IS_DEV_PROFILE ? 'qmember-dev' : 'qmember',
  orientation: 'portrait',
  userInterfaceStyle: 'light',
  // The family as the three corners of a QR code, on a printed photo. The PNGs are rendered
  // from the SVGs next to them (scripts/render-icons.sh). The adaptive layers are the full
  // 108 dp canvas; launchers show its middle.
  icon: './assets/icon/icon.png',
  android: {
    adaptiveIcon: {
      foregroundImage: './assets/icon/foreground.png',
      monochromeImage: './assets/icon/monochrome.png',
      backgroundColor: '#eeb48a',
    },
    // OQ #26: the permanent application ID. The dev profile adds `.dev`.
    package: IS_DEV_PROFILE ? 'io.github.v1ct0reo.qmember.dev' : 'io.github.v1ct0reo.qmember',
    versionCode: 6,
    permissions: PERMISSIONS,
    blockedPermissions: BLOCKED_PERMISSIONS,
    // Android's share menu (ADR 0026 §7): only the kinds the server takes. Plain text covers
    // links and notes too; they become a text document.
    intentFilters: ['SEND', 'SEND_MULTIPLE'].map((action) => ({
      action,
      category: ['DEFAULT'],
      data: SHARED_TYPES.map((mimeType) => ({ mimeType })),
    })),
    // The app holds no unique state (ADR 0021), and Keystore-encrypted secure-store values
    // can't be decrypted after a restore anyway. Re-pairing is the recovery path.
    allowBackup: false,
    predictiveBackGestureEnabled: false,
  },
  // Read at runtime by src/state/buildProfile.ts.
  extra: { buildProfile: PROFILE_ENV },
  plugins: [
    // minSdk 29 (OQ #11, kept by ADR 0021). Production keeps Android's default (no
    // cleartext). Debug builds allow it via the generated debug manifest, the dev profile via
    // usesCleartextTraffic; in both, src/api/url.ts limits it to the one configured host.
    [
      'expo-build-properties',
      { android: { minSdkVersion: 29, ...(IS_DEV_PROFILE ? { usesCleartextTraffic: true } : {}) } },
    ],
    'expo-secure-store',
    // The three fonts of the design (ADR 0025), all SIL OFL 1.1, built into the APK. Their
    // licences lie next to them in assets/fonts.
    [
      'expo-font',
      {
        android: {
          fonts: [
            {
              fontFamily: 'Figtree',
              fontDefinitions: [
                { path: './assets/fonts/Figtree-Regular.ttf', weight: 400 },
                { path: './assets/fonts/Figtree-SemiBold.ttf', weight: 600 },
                { path: './assets/fonts/Figtree-Bold.ttf', weight: 700 },
              ],
            },
            { fontFamily: 'Fraunces', fontDefinitions: [{ path: './assets/fonts/Fraunces-SemiBold.ttf', weight: 600 }] },
            { fontFamily: 'Kalam', fontDefinitions: [{ path: './assets/fonts/Kalam-Regular.ttf', weight: 400 }] },
          ],
        },
      },
    ],
    ['expo-video', { supportsBackgroundPlayback: false, supportsPictureInPicture: false }],
    // expo-audio's config plugin is deliberately not listed yet. Playback doesn't need it; it
    // only manages permissions and services, it always adds MODIFY_AUDIO_SETTINGS (outside
    // the ceiling), and it defaults to a background-playback service. Add it with recording,
    // with explicit options:
    //   ['expo-audio', { recordAudioAndroid: true, enableBackgroundPlayback: false,
    //                    enableBackgroundRecording: true }]
  ],
};

/**
 * The window behind the app while it starts, in the app's own background (NEUTRAL.wash in
 * src/theme.ts), in both themes the template switches between. Expo's template shows a
 * placeholder picture first, then light grey. Android 12 and newer draw the launcher icon on
 * this colour, but only if it is a named one.
 */
const START_COLOUR = '#f8f3ec';
const NAME = 'splashscreen_background';

const { assignColorValue } = AndroidConfig.Colors;
const { assignStylesValue } = AndroidConfig.Styles;

const withStartColour = withAndroidColors(config, (c) => {
  c.modResults = assignColorValue(c.modResults, { name: NAME, value: START_COLOUR });
  return c;
});

export default withAndroidStyles(withStartColour, (c) => {
  for (const [name, parent] of [['AppTheme', 'Theme.AppCompat.DayNight.NoActionBar'], ['Theme.App.SplashScreen', 'AppTheme']] as const) {
    c.modResults = assignStylesValue(c.modResults, { add: true, parent: { name, parent }, name: 'android:windowBackground', value: `@color/${NAME}` });
  }
  return c;
});
