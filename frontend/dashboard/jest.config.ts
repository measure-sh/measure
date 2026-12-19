/**
 * For a detailed explanation regarding each configuration property, visit:
 * https://jestjs.io/docs/configuration
 */

import type { Config } from "jest";
import nextJest from "next/jest.js";

const createJestConfig = nextJest({
  // Provide the path to your Next.js app to load next.config.mjs and .env files in your test environment
  dir: "./",
});

const config: Config = {
  // All imported modules in your tests should be mocked automatically
  // automock: false,

  // Stop running tests after `n` failures
  // bail: 0,

  // The directory where Jest should store its cached dependency information
  // cacheDirectory: "/private/var/folders/x1/rwh3tqm96_j_071xmgb_jcyh0000gn/T/jest_dx",

  // Automatically clear mock calls, instances, contexts and results before every test
  clearMocks: true,

  // Indicates whether the coverage information should be collected while executing the test
  // Coverage adds substantial CPU work to test runs, so only
  // `npm run test:coverage` collects it.
  collectCoverage: false,

  // An array of glob patterns indicating a set of files for which coverage information should be collected
  // collectCoverageFrom: undefined,

  // The directory where Jest should output its coverage files
  coverageDirectory: "coverage",

  // An array of regexp pattern strings used to skip coverage collection
  // coveragePathIgnorePatterns: [
  //   "/node_modules/"
  // ],

  // Indicates which provider should be used to instrument code for coverage
  coverageProvider: "v8",

  // A list of reporter names that Jest uses when writing coverage reports
  // coverageReporters: [
  //   "json",
  //   "text",
  //   "lcov",
  //   "clover"
  // ],

  // An object that configures minimum threshold enforcement for coverage results
  // coverageThreshold: undefined,

  // A path to a custom dependency extractor
  // dependencyExtractor: undefined,

  // Make calling deprecated APIs throw helpful error messages
  // errorOnDeprecated: false,

  // The default configuration for fake timers
  // fakeTimers: {
  //   "enableGlobally": false
  // },

  // Force coverage collection from ignored files using an array of glob patterns
  // forceCoverageMatch: [],

  // A path to a module which exports an async function that is triggered once before all test suites
  // globalSetup: undefined,

  // A path to a module which exports an async function that is triggered once after all test suites
  // globalTeardown: undefined,

  // A set of global variables that need to be available in all test environments
  globals: {
    fetch: () => {},
    Request: function () {},
  },

  // The maximum amount of workers used to run your tests. Can be specified as % or a number. E.g. maxWorkers: 10% will use 10% of your CPU amount + 1 as the maximum worker number. maxWorkers: 2 will use a maximum of 2 workers.
  // maxWorkers: "50%",

  // An array of directory names to be searched recursively up from the requiring module's location
  // moduleDirectories: [
  //   "node_modules"
  // ],

  // An array of file extensions your modules use
  // moduleFileExtensions: [
  //   "js",
  //   "mjs",
  //   "cjs",
  //   "jsx",
  //   "ts",
  //   "tsx",
  //   "json",
  //   "node"
  // ],

  // A map from regular expressions to module names or to arrays of module names that allow to stub out resources with a single module
  moduleNameMapper: {
    "^@/(.*)$": "<rootDir>/$1", // Map @ to the root directory
    // fumadocs-ui's ./mdx export only offers node/import conditions, which
    // jest's jsdom resolver does not try; point it at the client build the
    // browser bundle would get.
    "^fumadocs-ui/mdx$": "<rootDir>/node_modules/fumadocs-ui/dist/mdx.js",
    // yaml's export map serves its ESM browser build unless the node
    // condition applies, which jest's jsdom resolver does not try; point
    // it at the CJS build node would get.
    "^yaml$": "<rootDir>/node_modules/yaml/dist/index.js",
  },

  // Skip Next.js build output so jest-haste-map doesn't see duplicate
  // package.json from .next/standalone/ (output: "standalone" in next.config.mjs)
  modulePathIgnorePatterns: ["<rootDir>/.next/"],

  // Activates notifications for test results
  // notify: false,

  // An enum that specifies notification mode. Requires { notify: true }
  // notifyMode: "failure-change",

  // A preset that is used as a base for Jest's configuration
  // preset: undefined,

  // Run tests from one or more projects
  // projects: undefined,

  // Use this configuration option to add custom reporters to Jest
  // reporters: undefined,

  // Automatically reset mock state before every test
  // resetMocks: false,

  // Reset the module registry before running each individual test
  // resetModules: false,

  // A path to a custom resolver
  // resolver: undefined,

  // Automatically restore mock state and implementation before every test
  // restoreMocks: false,

  // The root directory that Jest should scan for tests and modules within
  // rootDir: undefined,

  // A list of paths to directories that Jest should use to search for files in
  // roots: [
  //   "<rootDir>"
  // ],

  // Allows you to use a custom runner instead of Jest's default test runner
  // runner: "jest-runner",

  // The paths to modules that run some code to configure or set up the testing environment before each test
  // setupFiles: [],

  // A list of paths to modules that run some code to configure or set up the testing framework before each test
  setupFilesAfterEnv: [
    "<rootDir>/__tests__/helpers/text_encoding.ts",
    "<rootDir>/__tests__/helpers/fetch_polyfill.ts",
  ],

  // The number of seconds after which a test is considered as slow and reported as such in the results.
  // slowTestThreshold: 5,

  // A list of paths to snapshot serializer modules Jest should use for snapshot testing
  // snapshotSerializers: [],

  // The test environment that will be used for testing
  testEnvironment: "jsdom",

  // Options that will be passed to the testEnvironment
  // testEnvironmentOptions: {},

  // Adds a location field to test results
  // testLocationInResults: false,

  // The glob patterns Jest uses to detect test files
  // testMatch: [
  //   "**/__tests__/**/*.[jt]s?(x)",
  //   "**/?(*.)+(spec|test).[tj]s?(x)"
  // ],

  // Integration tests have their own config (jest.integration.config.ts)
  // because MSW's ESM deps need different transformIgnorePatterns.
  // The __tests__/msw/ directory contains MSW helpers only used by
  // integration tests and can't resolve under the main config.
  testPathIgnorePatterns: [
    "/node_modules/",
    "__tests__/integration/",
    "__tests__/msw/",
    "__tests__/helpers/",
  ],

  // The regexp pattern or array of patterns that Jest uses to detect test files
  // testRegex: [],

  // This option allows the use of a custom results processor
  // testResultsProcessor: undefined,

  // This option allows use of a custom test runner
  // testRunner: "jest-circus/runner",

  // A map from regular expressions to paths to transformers
  // transform: undefined,

  // An array of regexp pattern strings that are matched against all source file paths, matched files will skip transformation
  // transformIgnorePatterns: [
  //   "/node_modules/",
  //   "\\.pnp\\.[^\\/]+$"
  // ],

  // An array of regexp pattern strings that are matched against all modules before the module loader will automatically return a mock for them
  // unmockedModulePathPatterns: undefined,

  // Indicates whether each individual test should be reported during the run
  // verbose: undefined,

  // An array of regexp patterns that are matched against all source file paths before re-running tests in watch mode
  // watchPathIgnorePatterns: [],

  // Whether to use watchman for file crawling
  // watchman: true,
};

const jestConfig = async () => {
  const baseConfig = await createJestConfig(config)();

  return {
    ...baseConfig,
    // Override next/jest's blanket node_modules ignore so Jest transforms the
    // ESM-only packages these tests need: the fumadocs packages and the @pierre
    // highlighter they import. The docs component tests render fumadocs-ui
    // components directly to pin the assumptions our wrappers make about their
    // internals; see __tests__/docs/. Also allow the remark/micromark markdown
    // toolchain through, which the standalone_markdown tests use to parse
    // markdown through remark. All other node_modules are still skipped.
    transformIgnorePatterns: [
      "/node_modules/(?!(fumadocs-ui|fumadocs-core|@fumadocs|@fuma-translate|@pierre|remark|remark-[^/]+|unified|unist-[^/]+|mdast-[^/]+|micromark|micromark-[^/]+|hast-[^/]+|vfile|vfile-[^/]+|bail|trough|zwitch|ccount|devlop|longest-streak|markdown-table|escape-string-regexp|decode-named-character-reference|character-entities|character-entities-[^/]+|character-reference-invalid|parse-entities|stringify-entities|is-plain-obj|is-decimal|is-alphanumerical|is-alphabetical|is-hexadecimal|estree-util-[^/]+|collapse-white-space|property-information|space-separated-tokens|comma-separated-tokens|style-to-js|style-to-object|web-namespaces|html-url-attributes|trim-lines)/)",
      "^.+\\.module\\.(css|sass|scss)$",
    ],
  };
};

export default jestConfig;
