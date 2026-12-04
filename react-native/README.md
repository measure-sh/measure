# React Native SDK for measure.sh

Mobile apps break, get to the root cause faster.

Measure is an open source tool to monitor mobile apps. This package contains the React Native SDK
which helps instrumenting your app easily.

Some features include:

- Capture JS crashes and native crashes automatically
- Monitor app health metrics such as launch times, crash rates and app sizes
- Get screenshots with crash reports
- View full event timelines of sessions with auto-tracked user interactions, navigation events, http
  calls, cpu usage, memory usage and more for deeper context
- Collect bug reports directly from users and manage them on the dashboard
- Optimize performance with traces
- Track custom events with additional business specific attributes
- Track handled exceptions explicitly

## Integration

### Install the SDK

Go to [measure.sh](https://measure.sh), create an app and generate your API key and API URL. Then install the package:

```sh
npm install @measuresh/react-native
```

### Expo

The easiest way to integrate Measure in an Expo app is via the config plugin. Add the plugin to
your `app.json` or `app.config.js`:

```json
{
  "expo": {
    "plugins": [
      [
        "@measuresh/react-native",
        {
          "androidApiKey": "YOUR_ANDROID_API_KEY",
          "androidApiUrl": "YOUR_ANDROID_API_URL",
          "iosApiKey": "YOUR_IOS_API_KEY",
          "iosApiUrl": "YOUR_IOS_API_URL"
        }
      ]
    ]
  }
}
```

Then run prebuild to apply the plugin:

```sh
npx expo prebuild
```

The plugin automatically:
- Adds the native iOS and Android SDKs
- Injects API credentials
- Initializes the SDK in `AppDelegate` (iOS) and `MainApplication` (Android)
- Adds `MeasureOkHttpApplicationInterceptor` for automatic HTTP tracking on Android
- Sets up a build phase to upload symbol files after each iOS build

#### Plugin options

Besides the API keys and URLs, the plugin takes these options:

| Option | Type | Default | Platforms | Description |
| --- | --- | --- | --- | --- |
| `enableFullCollectionMode` | `boolean` | `true` | iOS, Android | Override all sampling and send every event, including taps and network calls, from every session. Increases cost. Set to `false` to use sampling. |
| `enableLogging` | `boolean` | `false` | iOS, Android | Turn on internal SDK logs. |
| `autoStart` | `boolean` | `true` | iOS, Android | Start tracking automatically on init. |
| `maxDiskUsageInMb` | `number` | `50` | iOS, Android | Cap the disk space used for buffered data. Clamped between 20 and 1500. |
| `enableDiagnosticMode` | `boolean` | `false` | iOS, Android | Write all SDK logs to a file you can attach when reporting an SDK bug. |
| `enableDiagnosticModeGesture` | `boolean` | `false` | iOS | Export SDK logs with a two-finger double-tap share sheet. Requires `enableDiagnosticMode`. |
| `enableCppThrowSiteCapture` | `boolean` | `false` | iOS | Show where C++ exceptions are thrown in crash reports. See [C++ exceptions](https://measure.sh/docs/error-monitoring#c-exceptions). |
| `trackActivityIntentData` | `boolean` | `false` | Android | Capture the intent data used to launch an Activity. |
| `uploadSymbolsForVariants` | `string[]` | Every build | iOS, Android | Upload symbol files (dSYMs, ProGuard mappings and JS sourcemaps) only for these builds, e.g. `["release"]`. Names are matched ignoring case against the iOS build configuration and the Android variant name. |

Run `npx expo prebuild` again after changing an option.

### Vanilla React Native

#### Android

Add the API key and URL to your `AndroidManifest.xml`:

```xml
<application>
    <meta-data android:name="sh.measure.android.API_KEY" android:value="YOUR_API_KEY"/>
    <meta-data android:name="sh.measure.android.API_URL" android:value="YOUR_API_URL"/>
</application>
```

Add the Gradle plugin to your project-level `build.gradle`:

```groovy
buildscript {
    repositories {
        gradlePluginPortal()
    }
    dependencies {
        classpath("sh.measure.android.gradle:sh.measure.android.gradle.gradle.plugin:0.15.0")
    }
}
```

Add the SDK dependency and apply the plugin in your app-level `build.gradle`:

```groovy
dependencies {
    implementation("sh.measure:measure-android:0.24.1")
}

apply plugin: "sh.measure.android.gradle"
```

Register `MeasurePackage` in `MainApplication.kt`:

```kotlin
import sh.measure.rn.MeasurePackage

override fun getPackages(): List<ReactPackage> {
    val packages = PackageList(this).packages
    packages.add(MeasurePackage())
    return packages
}
```

Initialize the native SDK in `MainApplication.onCreate()`. The JavaScript `Measure.init` doesn't start it:

```kotlin
import sh.measure.android.Measure
import sh.measure.android.config.MeasureConfig

override fun onCreate() {
    super.onCreate()
    Measure.init(this, MeasureConfig())
}
```

#### iOS

Add the pod to your `Podfile`:

```ruby
pod 'MeasureReactNative', :path => '../node_modules/@measuresh/react-native'
```

Initialize the native SDK in your `AppDelegate`.

With `AppDelegate.swift`:

```swift
import Measure

// inside application(_:didFinishLaunchingWithOptions:)
let clientInfo = ClientInfo(apiKey: "YOUR_API_KEY", apiUrl: "YOUR_API_URL")
Measure.initialize(with: clientInfo, config: BaseMeasureConfig())
```

With `AppDelegate.mm`:

```objc
#import <measure-sh/MeasureSDK.h>

// inside application:didFinishLaunchingWithOptions:
[MeasureSDK initializeWithApiKey:@"YOUR_API_KEY" apiUrl:@"YOUR_API_URL" config:nil];
```

If your `Podfile` uses `use_frameworks!`, import `<MeasureReactNative/MeasureSDK.h>` instead.

To upload symbol files after each Release build, add a Run Script phase in Xcode after the
"Bundle React Native code and images" phase:

```sh
export SOURCEMAP_FILE="$(pwd)/main.jsbundle.map"
"$SRCROOT/../node_modules/@measuresh/react-native/scripts/upload_build_phase.sh" "YOUR_API_URL" "YOUR_API_KEY"
```

### Initialize the SDK

After native setup, initialize Measure in your JavaScript entry point:

```js
import { Measure, MeasureConfig } from '@measuresh/react-native';

Measure.init({
  config: new MeasureConfig({}),
});
```

### Verify Installation

Launch the app with the SDK integrated and navigate through a few screens. Data is sent to the
server periodically, so it may take a few seconds to appear. Check the `Usage` section in the
dashboard or navigate to the `Sessions` tab to see sessions being tracked.

## Documentation

Checkout our [documentation](https://measure.sh/docs) to learn more about Measure.
