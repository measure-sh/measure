# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [rn-v0.7.2] - 2026-12-15

### :bug: Bug fixes


- (**rn**): Stop the expo plugin registering the native module a second time by @adwinross in #5204

## [rn-v0.7.1] - 2026-12-14

### :bug: Bug fixes


- (**rn**): Update Measure iOS SDK to 0.19.1, fixing a crash when the app backgrounds during an app hang (#5197) by @adwinross

## [rn-v0.7.0] - 2026-12-04

### :bug: Bug fixes


- (**rn**): Drop exceptions while the sdk is stopped by @adwinross in #5124

### :hammer: Misc


- (**rn**): Prepare release 0.7.0 by @adwinross in #5129
- (**rn**): Remove cocoapods support by @adwinross

## [rn-v0.6.0] - 2026-11-30

### :hammer: Misc


- (**rn**): Prepare release 0.6.0 by @adwinross in #5079
- (**rn**): Relay upload headers as-is in patch upload by @adwinross in #5060
- (**rn**): Accept hyphenated mapping headers in patch upload by @detj in #5045

### :sparkles: New features


- (**rn**): Add option to upload symbols only for chosen variants by @adwinross in #5034
- (**rn**): Read layout snapshot settings from sdk config (#5050) by @abhaysood in #5055

## [rn-v0.5.1] - 2026-11-18

### :hammer: Misc


- (**rn**): Prepare release 0.5.1 by @adwinross in #5006

## [rn-v0.5.0] - 2026-11-13

### :bug: Bug fixes


- (**rn**): Read the app version from info.plist when uploading ios symbols by @adwinross in #4925
- (**rn**): Return whole milliseconds from getCurrentTime by @adwinross in #4919
- (**rn**): Keep the content of plain objects passed to trackError by @adwinross in #4917
- (**rn**): Stop trackHttpEvent crashing on android without a status code by @adwinross in #4915
- (**rn**): Update the ios upload phase when the api key or url changes by @adwinross in #4907
- (**rn**): Keep react native okhttp defaults on android by @adwinross in #4901
- (**rn**): Deliver ios shake events without the bridge by @adwinross in #4889

### :hammer: Misc


- (**rn**): Prepare release 0.5.0 by @adwinross in #4935
- (**rn**): Warn instead of failing the ios build on symbol upload errors by @adwinross in #4905
- (**rn**): Remove unused journey sampling rate (#4764) by @abhaysood
- (**rn**): Cap exception messages at 8192 characters (#4706) by @abhaysood in #4706

### :sparkles: New features


- (**rn**): Add native SDK config options to the expo plugin by @adwinross in #4927

## [rn-v0.4.2] - 2026-10-13

### :bug: Bug fixes


- (**rn**): Enforce validation limits on event fields (#4611) by @adwinross in #4611

### :hammer: Misc


- (**rn**): Prepare release 0.4.2 (#4623) by @abhaysood in #4623

## [rn-v0.4.1] - 2026-09-23

### :hammer: Misc


- (**rn**): Prepare release 0.4.1 (#4500) by @abhaysood in #4500

## [rn-v0.4.0] - 2026-09-22

### :hammer: Misc


- (**rn**): Prepare release 0.4.0 (#4491) by @abhaysood in #4491
- (**rn**): Remove unused dev dependencies (#4463) by @adwinross in #4463
- (**rn**): Bump vulnerable transitive deps (#4449) by @adwinross in #4449
- (**rn**): Add patch attributes to native events (#4404) by @adwinross in #4404
- (**rn**): Remove example apps (#4415) by @adwinross in #4415

## [rn-v0.3.1] - 2026-09-09

### :bug: Bug fixes


- (**rn**): Validate dynamic config field types (#4433) by @adwinross in #4433

### :hammer: Misc


- (**rn**): Prepare release 0.3.1 (#4434) by @abhaysood in #4434

## [rn-v0.3.0] - 2026-09-02

### :books: Documentation


- (**rn**): Update link in upload build script (#4258) by @detj in #4258

### :hammer: Misc


- (**rn**): Prepare release 0.3.0 (#4369) by @abhaysood in #4369

### :sparkles: New features


- (**rn**): Collect expo update attributes for events and spans (#4197) by @adwinross in #4197

## [rn-v0.2.0] - 2026-07-24

### :hammer: Misc


- (**rn**): Prepare release 0.2.0 (#4140) by @abhaysood in #4140
- (**rn**): Add patch version parameter to upload patch script (#4135) by @adwinross in #4135
- (**rn**): Add spm support for measure dependencies (#4029) by @adwinross in #4029
- (**rn**): Add github workflow to prepare release (#3927) by @adwinross in #3927

### :recycle: Refactor


- (**rn**): Use logger instead of internalConsole in collectors by @abhaysood in #4021

### :sparkles: New features


- (**rn**): Implement logging (#4021) by @abhaysood
- (**rn**): Add symbolication support for over the air update (#4005) by @adwinross in #4005

## [rn-v0.1.1] - 2026-06-16

### :hammer: Misc


- (**rn**): Prepare sdk release 0.1.1 (#3916) by @adwinross in #3916
- (**rn**): Update package.json (#3906) by @adwinross in #3906
- (**rn**): Update expo plugin to add sdk initlaisation code (#3904) by @adwinross in #3904
- (**rn**): Keep React Native view class names for gesture target (#3915) by @abhaysood in #3915

## [rn-v0.1.0] - 2026-06-11

### :bug: Bug fixes


- (**rn**): Update http method name to be lowercased (#3682) by @adwinross in #3682
- (**rn**): Convert checkpoint NSNumber values to Int64 in trackSpan (#3662) by @adwinross in #3662
- (**rn**): Implement native module for start and stop sdk apis (#3655) by @adwinross in #3655
- (**rn**): Fix bugs in public API and native bridge layer (#3517) by @adwinross in #3517
- (**rn**): Add proper screenshot masking (#3054) by @adwinross in #3054

### :hammer: Misc


- (**rn**): Prepare rn release 0.1.0 (#3895) by @adwinross in #3895
- (**rn**): Fix typescript lint and typecheck error (#3878) by @adwinross in #3878
- (**rn**): Add upload build script (#3874) by @adwinross in #3874
- (**rn**): Remove enableFullCollectionMode from measure config (#3759) by @adwinross in #3759
- (**rn**): Remove capture layout snapshot api (#3679) by @adwinross in #3679
- (**rn**): Use named parameters instead of positional parameter (#3656) by @adwinross in #3656
- (**rn**): Update package.json (#3652) by @adwinross in #3652
- (**rn**): Update project config (#3354) by @adwinross in #3354
- (**rn**): Update measure config and default event collection (#2961) by @adwinross in #2961
- (**rn**): Update gradle version in example app (#2959) by @adwinross in #2959
- (**rn**): Initialize native sdks in main thread (#2670) by @adwinross in #2670
- (**rn**): Add ci test script (#2623) by @adwinross in #2623
- (**rn**): Setup react native package with ios and android integration (#2463) by @adwinross in #2463

### :recycle: Refactor


- (**rn**): Use signal processor to track exceptions (#2908) by @adwinross in #2908
- (**rn**): Refactor build scripts (#2634) by @abhaysood in #2634

### :sparkles: New features


- (**rn**): Implement crash tracking for react native (#3757) by @adwinross in #3757
- (**rn**): Add diagnostic mode for SDK logging (#3456) by @adwinross in #3456
- (**rn**): Add dynamic config and modify initialization  (#3128) by @adwinross in #3128
- (**rn**): Expose api to get session id (#3045) by @adwinross in #3045
- (**rn**): Implement bug reporting (#3015) by @adwinross in #3015
- (**rn**): Track http events automatically (#2998) by @adwinross in #2998
- (**rn**): Expose api to track http events manually (#2991) by @adwinross in #2991
- (**rn**): Expose apis to set and clear user id (#2976) by @adwinross in #2976
- (**rn**): Implement performance tracing (#2887) by @adwinross in #2887
- (**rn**): Add screen view event tracking (#2757) by @adwinross in #2757
- (**rn**): Track custom events (#2705) by @adwinross in #2705
- (**rn**): Add exception tracking (#2628) by @adwinross in #2628
- (**rn**): Add sdk initialization api (#2505) by @adwinross in #2505

[rn-v0.7.1]: https://github.com/measure-sh/measure/compare/rn-v0.7.0..rn-v0.7.1
[rn-v0.7.0]: https://github.com/measure-sh/measure/compare/rn-v0.6.0..rn-v0.7.0
[rn-v0.6.0]: https://github.com/measure-sh/measure/compare/rn-v0.5.1..rn-v0.6.0
[rn-v0.5.1]: https://github.com/measure-sh/measure/compare/rn-v0.5.0..rn-v0.5.1
[rn-v0.5.0]: https://github.com/measure-sh/measure/compare/rn-v0.4.2..rn-v0.5.0
[rn-v0.4.2]: https://github.com/measure-sh/measure/compare/rn-v0.4.1..rn-v0.4.2
[rn-v0.4.1]: https://github.com/measure-sh/measure/compare/rn-v0.4.0..rn-v0.4.1
[rn-v0.4.0]: https://github.com/measure-sh/measure/compare/rn-v0.3.1..rn-v0.4.0
[rn-v0.3.1]: https://github.com/measure-sh/measure/compare/rn-v0.3.0..rn-v0.3.1
[rn-v0.3.0]: https://github.com/measure-sh/measure/compare/rn-v0.2.0..rn-v0.3.0
[rn-v0.2.0]: https://github.com/measure-sh/measure/compare/rn-v0.1.1..rn-v0.2.0
[rn-v0.1.1]: https://github.com/measure-sh/measure/compare/rn-v0.1.0..rn-v0.1.1

