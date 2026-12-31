#!/usr/bin/env bash
# Builds a new Flutter app that uses measure_flutter, in debug and release.
# measure-android must already be in the local Maven repository.
#
# Usage: build-android-plugin.sh <agp> <gradle> <kotlin> <built-in kotlin: true|false>
set -euo pipefail

if [ $# -ne 4 ]; then
  echo "usage: $0 <agp> <gradle> <kotlin> <built-in kotlin: true|false>"
  exit 1
fi

export AGP="$1" GRADLE="$2" KOTLIN="$3" BUILT_IN_KOTLIN="$4"
PLUGIN="$(cd "$(dirname "$0")/../packages/measure_flutter" && pwd)"
APP="$(mktemp -d)/plugin_app"
trap 'rm -rf "$(dirname "$APP")"' EXIT

flutter create --template app --platforms android "$APP"
cd "$APP"
flutter pub add measure_flutter --path "$PLUGIN"

perl -pi -e 's/(com\.android\.application"\) version ")[^"]*/$1$ENV{AGP}/; s/(org\.jetbrains\.kotlin\.android"\) version ")[^"]*/$1$ENV{KOTLIN}/' android/settings.gradle.kts
perl -pi -e 's/gradle-[0-9.]+-(all|bin)/gradle-$ENV{GRADLE}-bin/' android/gradle/wrapper/gradle-wrapper.properties
perl -pi -e 's/mavenCentral\(\)/mavenCentral()\n        mavenLocal()/' android/build.gradle.kts
# Flutter writes its own value during the build when this is missing.
perl -ni -e 'print unless /^android\.builtInKotlin=/' android/gradle.properties
echo "android.builtInKotlin=$BUILT_IN_KOTLIN" >> android/gradle.properties

# A template change could make a replacement above do nothing.
grep -qF "com.android.application\") version \"$AGP\"" android/settings.gradle.kts
grep -qF "org.jetbrains.kotlin.android\") version \"$KOTLIN\"" android/settings.gradle.kts
grep -qF "gradle-$GRADLE-bin.zip" android/gradle/wrapper/gradle-wrapper.properties
grep -qF "mavenLocal()" android/build.gradle.kts

flutter build apk --debug
flutter build apk --release
