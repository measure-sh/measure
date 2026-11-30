const {
  withPodfile,
  withMainApplication,
  withAppBuildGradle,
  withProjectBuildGradle,
  withXcodeProject,
  withAndroidManifest,
  withAppDelegate,
} = require('@expo/config-plugins');
const { mergeContents, removeContents } = require('@expo/config-plugins/build/utils/generateCode');

// When installed, this file lives at:
//   node_modules/@measuresh/react-native/plugin/index.js
// So the package root is one directory up from __dirname.
// From the iOS project (ios/) the package is at ../node_modules/@measuresh/react-native.
const PACKAGE_NAME = '@measuresh/react-native';
const IOS_POD_PATH = `../node_modules/${PACKAGE_NAME}`;

const MEASURE_POD_TAG = `# ${PACKAGE_NAME}`;
const MEASURE_POD_LINES = `
  ${MEASURE_POD_TAG}
  pod 'MeasureReactNative', :path => '${IOS_POD_PATH}'
`;

const BUNDLE_PHASE_NAME = 'Bundle React Native code and images';
const UPLOAD_PHASE_NAME = 'Upload Measure Symbol Files';

const UPLOAD_PHASE_INPUT_PATHS = [
  JSON.stringify(
    '$(DWARF_DSYM_FOLDER_PATH)/$(DWARF_DSYM_FILE_NAME)/Contents/Resources/DWARF/$(EXECUTABLE_NAME)'
  ),
];
const SOURCEMAP_EXPORT = 'export SOURCEMAP_FILE="$(pwd)/main.jsbundle.map"';
const IOS_VARIANTS_FLAG = '--variants';

const ANDROID_APPLY_PLUGIN = 'apply plugin: "sh.measure.android.gradle"';
const ANDROID_UPLOAD_FILTER_TAG = 'measure-upload-symbols-for-variants';

const groovyString = (value) => `'${value.replace(/\\/g, '\\\\').replace(/'/g, "\\'")}'`;
const shellString = (value) => `'${value.replace(/'/g, `'\\''`)}'`;

const androidUploadFilter = (variants) => `def measureUploadVariants = [${variants.map(groovyString).join(', ')}] as Set
def measureSkippedUploadTasks = [] as Set
androidComponents {
    onVariants(selector().all()) { variant ->
        if (!measureUploadVariants.contains(variant.name.toLowerCase(Locale.ROOT))) {
            measureSkippedUploadTasks.add("upload\${variant.name.capitalize()}BuildToMeasure".toString())
        }
    }
}
tasks.configureEach { task ->
    if (measureSkippedUploadTasks.contains(task.name)) {
        task.enabled = false
    }
}`;

const ANDROID_META_KEY_API_KEY = 'sh.measure.android.API_KEY';
const ANDROID_META_KEY_API_URL = 'sh.measure.android.API_URL';

// ─── SDK config options ──────────────────────────────────────────────────────

// Plugin options passed to the native SDK config. Listed in the order the iOS
// `BaseMeasureConfig` initializer takes them.
const SDK_CONFIG_OPTIONS = {
  enableLogging: { type: 'boolean', ios: true, android: true },
  autoStart: { type: 'boolean', ios: true, android: true },
  maxDiskUsageInMb: { type: 'integer', min: 20, max: 1500, ios: true, android: true },
  enableFullCollectionMode: { type: 'boolean', ios: true, android: true },
  enableDiagnosticMode: { type: 'boolean', ios: true, android: true },
  enableDiagnosticModeGesture: { type: 'boolean', ios: true, android: false },
  enableCppThrowSiteCapture: { type: 'boolean', ios: true, android: false },
  trackActivityIntentData: { type: 'boolean', ios: false, android: true },
};

// Defaults the plugin sets on top of the native SDK defaults.
const PLUGIN_DEFAULTS = {
  enableFullCollectionMode: true,
};

// The Objective-C `MSRConfig` initializer takes every option, so options that
// aren't set fall back to these. They match the iOS SDK defaults.
const IOS_SDK_DEFAULTS = {
  enableLogging: false,
  autoStart: true,
  maxDiskUsageInMb: 50,
  enableFullCollectionMode: false,
  enableDiagnosticMode: false,
  enableDiagnosticModeGesture: false,
  enableCppThrowSiteCapture: false,
};

const CREDENTIAL_OPTIONS = ['androidApiKey', 'androidApiUrl', 'iosApiKey', 'iosApiUrl'];

const BUILD_OPTIONS = ['uploadSymbolsForVariants'];

// Returns the lowercased variant names to upload symbols for, or undefined to
// upload for every build.
function parseUploadSymbolsForVariants(options) {
  const value = options.uploadSymbolsForVariants;
  if (value === undefined) return undefined;
  const valid =
    Array.isArray(value) &&
    value.length > 0 &&
    value.every((name) => typeof name === 'string' && name.trim() !== '' && !name.includes(','));
  if (!valid) {
    throw new Error(
      `${PACKAGE_NAME}: uploadSymbolsForVariants must be a non-empty array of variant names without commas, got ${JSON.stringify(value)}`
    );
  }
  return [...new Set(value.map((name) => name.toLowerCase()))];
}

function parseSdkConfig(options) {
  for (const name of Object.keys(options)) {
    if (
      !(name in SDK_CONFIG_OPTIONS) &&
      !CREDENTIAL_OPTIONS.includes(name) &&
      !BUILD_OPTIONS.includes(name)
    ) {
      console.warn(`${PACKAGE_NAME}: ignoring unknown plugin option "${name}".`);
    }
  }

  const sdkConfig = { ...PLUGIN_DEFAULTS };
  for (const [name, { type, min, max }] of Object.entries(SDK_CONFIG_OPTIONS)) {
    const value = options[name];
    if (value === undefined) continue;

    const valid =
      type === 'boolean'
        ? typeof value === 'boolean'
        : Number.isInteger(value) && value >= min && value <= max;
    if (!valid) {
      const expected = type === 'boolean' ? 'a boolean' : `an integer between ${min} and ${max}`;
      throw new Error(
        `${PACKAGE_NAME}: ${name} must be ${expected}, got ${JSON.stringify(value)}`
      );
    }
    sdkConfig[name] = value;
  }
  return sdkConfig;
}

function sdkOptionsFor(platform, sdkConfig) {
  return Object.keys(SDK_CONFIG_OPTIONS).filter(
    (name) => SDK_CONFIG_OPTIONS[name][platform] && sdkConfig[name] !== undefined
  );
}

// ─── iOS: Podfile ────────────────────────────────────────────────────────────

function injectMeasurePods(contents) {
  if (!contents.includes(MEASURE_POD_TAG)) {
    return contents.replace(
      /use_react_native!\([\s\S]*?\)/,
      (match) => `${match}\n\n${MEASURE_POD_LINES}`
    );
  }
  return contents;
}

function withMeasureIos(config) {
  return withPodfile(config, (config) => {
    config.modResults.contents = injectMeasurePods(config.modResults.contents);
    return config;
  });
}

// ─── iOS: AppDelegate ────────────────────────────────────────────────────────

function withMeasureAppDelegate(config, { iosApiKey, iosApiUrl, sdkConfig }) {
  return withAppDelegate(config, (config) => {
    const { contents, language } = config.modResults;

    if (language === 'objcpp' || language === 'objc') {
      config.modResults.contents = injectMeasureObjC(contents, iosApiKey, iosApiUrl, sdkConfig);
    } else if (language === 'swift') {
      config.modResults.contents = injectMeasureSwift(contents, iosApiKey, iosApiUrl, sdkConfig);
    }

    return config;
  });
}

function injectMeasureObjC(contents, apiKey, apiUrl, sdkConfig) {
  const imports = [
    '#if __has_include(<measure-sh/MeasureSDK.h>)',
    '#import <measure-sh/MSRConfig.h>',
    '#import <measure-sh/MeasureSDK.h>',
    '#else',
    '#import <MeasureReactNative/MSRConfig.h>',
    '#import <MeasureReactNative/MeasureSDK.h>',
    '#endif',
  ].join('\n');
  contents = mergeContents({
    src: contents,
    newSrc: imports,
    tag: 'measure-imports',
    anchor: /#import\s+["<][^\n]+/,
    offset: 1,
    comment: '//',
  }).contents;

  // Inject SDK init before the final return statement
  const c = { ...IOS_SDK_DEFAULTS, ...sdkConfig };
  const objcBool = (value) => (value ? 'YES' : 'NO');
  const initCode = [
    `  MSRConfig *config = [[MSRConfig alloc] initWithEnableLogging:${objcBool(c.enableLogging)}`,
    `                                                     autoStart:${objcBool(c.autoStart)}`,
    `                                      enableFullCollectionMode:${objcBool(c.enableFullCollectionMode)}`,
    `                                        requestHeadersProvider:NULL`,
    `                                              maxDiskUsageInMb:@${c.maxDiskUsageInMb}`,
    `                                          enableDiagnosticMode:${objcBool(c.enableDiagnosticMode)}`,
    `                                   enableDiagnosticModeGesture:${objcBool(c.enableDiagnosticModeGesture)}`,
    `                                     enableCppThrowSiteCapture:${objcBool(c.enableCppThrowSiteCapture)}];`,
    `  [MeasureSDK initializeWithApiKey:@"${apiKey}" apiUrl:@"${apiUrl}" config:config];`,
  ].join('\n');

  contents = mergeContents({
    src: contents,
    newSrc: initCode,
    tag: 'measure-init',
    anchor: /return \[super application:application didFinishLaunchingWithOptions:launchOptions\]/,
    offset: 0,
    comment: '//',
  }).contents;

  return contents;
}

function injectMeasureSwift(contents, apiKey, apiUrl, sdkConfig) {
  // Inject `import Measure` after the last import line
  contents = mergeContents({
    src: contents,
    newSrc: 'import Measure',
    tag: 'measure-import',
    anchor: /^import\s+\w+/m,
    offset: 1,
    comment: '//',
  }).contents;

  const configArgs = sdkOptionsFor('ios', sdkConfig)
    .map((name) => `${name}: ${sdkConfig[name]}`)
    .join(', ');
  const initCode = [
    `    let clientInfo = ClientInfo(apiKey: "${apiKey}", apiUrl: "${apiUrl}")`,
    `    let measureConfig = BaseMeasureConfig(${configArgs})`,
    `    Measure.initialize(with: clientInfo, config: measureConfig)`,
  ].join('\n');

  // Expo: anchor on bindReactNativeFactory; vanilla RN: anchor on window = UIWindow
  const anchor = contents.includes('bindReactNativeFactory')
    ? /bindReactNativeFactory\(/
    : /window\s*=\s*UIWindow\(/;

  contents = mergeContents({
    src: contents,
    newSrc: initCode,
    tag: 'measure-init',
    anchor,
    offset: 0,
    comment: '//',
  }).contents;

  return contents;
}

function withMeasureSpmSwiftIncludePaths(config) {
  return withXcodeProject(config, (config) => {
    const project = config.modResults;

    const nativeTargets = project.pbxNativeTargetSection();
    const appEntry = Object.entries(nativeTargets).find(
      ([, t]) => t && t.productType === '"com.apple.product-type.application"'
    );
    if (!appEntry) return config;
    const [, appTarget] = appEntry;

    // Directory where the pod's SPM build emits Measure.swiftmodule.
    const searchPath = '${SYMROOT}/${CONFIGURATION}${EFFECTIVE_PLATFORM_NAME}/';

    const configList = project.pbxXCConfigurationList()[appTarget.buildConfigurationList];
    if (!configList) return config;
    const buildConfigs = project.pbxXCBuildConfigurationSection();

    configList.buildConfigurations.forEach(({ value }) => {
      const settings = buildConfigs[value] && buildConfigs[value].buildSettings;
      if (!settings) return;
      const withoutSearchPath = (entry) => {
        const value = String(entry).replace(/^"|"$/g, '');
        if (!value.includes(searchPath)) return value;
        return value
          .split(/\s+/)
          .filter((part) => part && part !== searchPath)
          .join(' ');
      };
      const existing = settings.SWIFT_INCLUDE_PATHS;
      if (Array.isArray(existing)) {
        const others = existing.map(withoutSearchPath).filter(Boolean);
        settings.SWIFT_INCLUDE_PATHS = [...others, searchPath].map((path) => `"${path}"`);
      } else {
        const others = withoutSearchPath(existing || '$(inherited)');
        settings.SWIFT_INCLUDE_PATHS = `"${[others, searchPath].filter(Boolean).join(' ')}"`;
      }
    });

    return config;
  });
}

// ─── iOS: Xcode build phases ─────────────────────────────────────────────────

function withMeasureXcodeBuildPhases(config, { iosApiKey, iosApiUrl, uploadSymbolsForVariants }) {
  return withXcodeProject(config, (config) => {
    const xcodeProject = config.modResults;
    const shellScriptPhases =
      xcodeProject.hash.project.objects['PBXShellScriptBuildPhase'] || {};

    // 1. Inject SOURCEMAP_FILE into the bundle build phase
    for (const phase of Object.values(shellScriptPhases)) {
      if (typeof phase !== 'object' || !phase.name) continue;
      const name = phase.name.replace(/^"|"$/g, '');
      if (name !== BUNDLE_PHASE_NAME) continue;

      try {
        const script = JSON.parse(phase.shellScript);
        if (!script.includes('SOURCEMAP_FILE')) {
          phase.shellScript = JSON.stringify(`${SOURCEMAP_EXPORT}\n${script}`);
        }
      } catch {
        // If parsing fails leave the phase untouched
      }
      break;
    }

    // 2. Add the upload build phase, or update its API URL and key if it exists
    const uploadScript =
      `"$SRCROOT/../node_modules/${PACKAGE_NAME}/scripts/upload_build_phase.sh" "${iosApiUrl}" "${iosApiKey}"` +
      (uploadSymbolsForVariants
        ? ` ${IOS_VARIANTS_FLAG} ${shellString(uploadSymbolsForVariants.join(','))}`
        : '');
    const existingPhase = Object.values(shellScriptPhases).find((phase) => {
      if (typeof phase !== 'object' || !phase.shellScript) return false;
      try {
        return JSON.parse(phase.shellScript).includes('upload_build_phase.sh');
      } catch {
        return false;
      }
    });

    if (existingPhase) {
      existingPhase.shellScript = JSON.stringify(uploadScript);
      existingPhase.inputPaths = UPLOAD_PHASE_INPUT_PATHS;
    } else {
      const nativeTargets = xcodeProject.pbxNativeTargetSection();
      const appTargetEntry = Object.entries(nativeTargets).find(
        ([, t]) => t.productType === '"com.apple.product-type.application"'
      );

      if (appTargetEntry) {
        const [targetKey] = appTargetEntry;
        xcodeProject.addBuildPhase(
          [],
          'PBXShellScriptBuildPhase',
          UPLOAD_PHASE_NAME,
          targetKey,
          {
            inputPaths: UPLOAD_PHASE_INPUT_PATHS,
            shellPath: '/bin/bash',
            shellScript: uploadScript,
            showEnvVarsInLog: 0,
            runOnlyForDeploymentPostprocessing: 0,
          }
        );
      }
    }

    return config;
  });
}

// ─── Android: AndroidManifest.xml ─────────────────────────────────────────────

function withMeasureAndroidManifest(config, { androidApiKey, androidApiUrl }) {
  return withAndroidManifest(config, (config) => {
    const application = config.modResults.manifest.application?.[0];
    if (!application) return config;

    if (!application['meta-data']) {
      application['meta-data'] = [];
    }

    const metaData = application['meta-data'];

    const setMetaData = (name, value) => {
      const existing = metaData.find((m) => m.$?.['android:name'] === name);
      if (existing) {
        existing.$['android:value'] = value;
      } else {
        metaData.push({ $: { 'android:name': name, 'android:value': value } });
      }
    };

    setMetaData(ANDROID_META_KEY_API_KEY, androidApiKey);
    setMetaData(ANDROID_META_KEY_API_URL, androidApiUrl);

    return config;
  });
}

// ─── Android: project-level build.gradle ─────────────────────────────────────

function withMeasureProjectBuildGradle(config) {
  return withProjectBuildGradle(config, (mod) => {
    // Ensure gradlePluginPortal() is present so the Measure Gradle plugin resolves
    mod.modResults.contents = mergeContents({
      src: mod.modResults.contents,
      newSrc: '    gradlePluginPortal()',
      tag: 'measure-gradle-portal',
      anchor: /repositories\s*\{/,
      offset: 1,
      comment: '//',
    }).contents;

    // Add Measure Gradle plugin classpath
    mod.modResults.contents = mergeContents({
      src: mod.modResults.contents,
      newSrc: '    classpath("sh.measure.android.gradle:sh.measure.android.gradle.gradle.plugin:0.15.0")',
      tag: 'measure-classpath',
      anchor: /dependencies\s*\{/,
      offset: 1,
      comment: '//',
    }).contents;

    return mod;
  });
}

// ─── Android: app/build.gradle ───────────────────────────────────────────────

function withMeasureAppBuildGradle(config, { uploadSymbolsForVariants }) {
  return withAppBuildGradle(config, (mod) => {
    // Add measure-android dependency
    mod.modResults.contents = mergeContents({
      src: mod.modResults.contents,
      newSrc: '    implementation("sh.measure:measure-android:0.24.0")',
      tag: 'measure-dependency',
      anchor: /dependencies\s*\{/,
      offset: 1,
      comment: '//',
    }).contents;

    // Apply the Measure Gradle plugin AFTER all other plugins so that
    // com.android.application is already applied when Measure checks for it.
    if (!mod.modResults.contents.includes(ANDROID_APPLY_PLUGIN)) {
      mod.modResults.contents = mod.modResults.contents.trimEnd() + `\n${ANDROID_APPLY_PLUGIN}\n`;
    }

    if (uploadSymbolsForVariants) {
      mod.modResults.contents = mergeContents({
        src: mod.modResults.contents,
        newSrc: androidUploadFilter(uploadSymbolsForVariants),
        tag: ANDROID_UPLOAD_FILTER_TAG,
        anchor: ANDROID_APPLY_PLUGIN,
        offset: 1,
        comment: '//',
      }).contents;
    } else {
      mod.modResults.contents = removeContents({
        src: mod.modResults.contents,
        tag: ANDROID_UPLOAD_FILTER_TAG,
      }).contents;
    }

    return mod;
  });
}

// ─── Android: MainApplication ────────────────────────────────────────────────

const ANDROID_IMPORTS = [
  'import sh.measure.rn.MeasurePackage',
  'import sh.measure.android.Measure',
  'import sh.measure.android.config.MeasureConfig',
  'import okhttp3.OkHttpClient',
  'import com.facebook.react.modules.network.OkHttpClientFactory',
  'import com.facebook.react.modules.network.OkHttpClientProvider',
  'import sh.measure.android.okhttp.MeasureOkHttpApplicationInterceptor',
  'import sh.measure.android.okhttp.MeasureEventListenerFactory',
].join('\n');

const ANDROID_PACKAGE_REGISTRATION = 'packages.add(MeasurePackage())';

const androidMeasureInit = (sdkConfig) => [
  '    Measure.init(',
  '      this,',
  '      measureConfig = MeasureConfig(',
  ...sdkOptionsFor('android', sdkConfig).map((name) => `        ${name} = ${sdkConfig[name]},`),
  '      )',
  '    )',
  '    OkHttpClientProvider.setOkHttpClientFactory(object : OkHttpClientFactory {',
  '      override fun createNewNetworkModuleClient(): OkHttpClient {',
  '        return OkHttpClientProvider.createClientBuilder(applicationContext)',
  '          .addInterceptor(MeasureOkHttpApplicationInterceptor())',
  '          .eventListenerFactory(MeasureEventListenerFactory(null))',
  '          .build()',
  '      }',
  '    })',
].join('\n');

function withMeasureMainApplication(config, { sdkConfig, initSdk }) {
  return withMainApplication(config, (mod) => {
    // Inject all imports after the package declaration
    mod.modResults.contents = mergeContents({
      src: mod.modResults.contents,
      newSrc: ANDROID_IMPORTS,
      tag: 'measure-imports',
      anchor: /^package\s+\S+/m,
      offset: 1,
      comment: '//',
    }).contents;

    // Register MeasurePackage — supports both the legacy `return packages` pattern
    // (older RN / Expo) and the newer `PackageList(this).packages.apply {}` pattern
    // (Expo 56+ / RN 0.85+).
    if (mod.modResults.contents.includes('PackageList(this).packages.apply')) {
      mod.modResults.contents = mergeContents({
        src: mod.modResults.contents,
        newSrc: '          add(MeasurePackage())',
        tag: 'measure-package',
        anchor: /PackageList\(this\)\.packages\.apply\s*\{/,
        offset: 1,
        comment: '//',
      }).contents;
    } else {
      mod.modResults.contents = mergeContents({
        src: mod.modResults.contents,
        newSrc: `            ${ANDROID_PACKAGE_REGISTRATION}`,
        tag: 'measure-package',
        anchor: /return\s+packages/,
        offset: 0,
        comment: '//',
      }).contents;
    }

    // Inject Measure.init + OkHttp setup after super.onCreate()
    if (initSdk) {
      mod.modResults.contents = mergeContents({
        src: mod.modResults.contents,
        newSrc: androidMeasureInit(sdkConfig),
        tag: 'measure-init',
        anchor: /super\.onCreate\(\)/,
        offset: 1,
        comment: '//',
      }).contents;
    }

    return mod;
  });
}

// ─── Entry point ─────────────────────────────────────────────────────────────

module.exports = function withMeasurePlugin(config, options = {}) {
  const { androidApiKey, androidApiUrl, iosApiKey, iosApiUrl } = options;
  const sdkConfig = parseSdkConfig(options);
  const uploadSymbolsForVariants = parseUploadSymbolsForVariants(options);

  // iOS
  config = withMeasureIos(config);
  config = withMeasureSpmSwiftIncludePaths(config);
  if (iosApiKey && iosApiUrl) {
    config = withMeasureAppDelegate(config, { iosApiKey, iosApiUrl, sdkConfig });
    config = withMeasureXcodeBuildPhases(config, {
      iosApiKey,
      iosApiUrl,
      uploadSymbolsForVariants,
    });
  }

  // Android
  config = withMeasureProjectBuildGradle(config);
  config = withMeasureAppBuildGradle(config, { uploadSymbolsForVariants });
  const hasAndroidCredentials = Boolean(androidApiKey && androidApiUrl);
  config = withMeasureMainApplication(config, { sdkConfig, initSdk: hasAndroidCredentials });
  if (hasAndroidCredentials) {
    config = withMeasureAndroidManifest(config, { androidApiKey, androidApiUrl });
  }

  return config;
};
