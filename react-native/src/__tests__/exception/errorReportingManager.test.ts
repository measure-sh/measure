import { buildExceptionPayload } from '../../exception/exceptionBuilder';
import { ErrorReportingManager } from '../../exception/errorReportingManager';

jest.mock('../../exception/exceptionBuilder', () => ({
  buildExceptionPayload: jest.fn(() => ({ fake: 'payload' })),
}));
jest.mock('../../native/measureBridge', () => ({
  trackEvent: jest.fn(() => Promise.resolve()),
}));

describe('ErrorReportingManager', () => {
  let logger: any;
  let timeProvider: any;
  let signalProcessor: any;
  let manager: ErrorReportingManager;

  beforeEach(() => {
    logger = { log: jest.fn(), internalLog: jest.fn() };
    timeProvider = { now: jest.fn(() => 123456) };
    signalProcessor = { trackEvent: jest.fn(() => Promise.resolve()) };
    (global as any).ErrorUtils = {
      getGlobalHandler: jest.fn(() => jest.fn()),
      setGlobalHandler: jest.fn(),
    };
    (buildExceptionPayload as jest.Mock).mockClear();
    manager = new ErrorReportingManager(timeProvider, logger, signalProcessor);
  });

  it('installs global error handler on enable', () => {
    manager.enable();

    expect((global as any).ErrorUtils.setGlobalHandler).toHaveBeenCalled();
    expect(logger.internalLog).toHaveBeenCalledWith(
      'info',
      'Global error handler installed.'
    );
  });

  it('is idempotent — calling enable twice installs handler only once', () => {
    manager.enable();
    manager.enable();

    expect((global as any).ErrorUtils.setGlobalHandler).toHaveBeenCalledTimes(
      1
    );
  });

  it('captures a fatal exception and forwards to trackEvent', async () => {
    const previousHandler = jest.fn();
    (global as any).ErrorUtils.getGlobalHandler.mockReturnValue(
      previousHandler
    );

    manager.enable();

    const [installedHandler] = (
      (global as any).ErrorUtils.setGlobalHandler as jest.Mock
    ).mock.calls[0];
    const err = new Error('Something went wrong');

    await installedHandler(err, true);

    expect(buildExceptionPayload).toHaveBeenCalledWith(err, 'fatal');
    expect(logger.log).toHaveBeenCalledWith('fatal', 'Fatal exception', err, {
      fake: 'payload',
    });
    expect(signalProcessor.trackEvent).toHaveBeenCalled();
  });

  it('does not capture when isFatal is undefined', async () => {
    manager.enable();

    const [installedHandler] = (
      (global as any).ErrorUtils.setGlobalHandler as jest.Mock
    ).mock.calls[0];
    await installedHandler(new Error('Non-fatal'), undefined);

    expect(buildExceptionPayload).not.toHaveBeenCalled();
  });

  it('does not capture when isFatal is false', async () => {
    manager.enable();

    const [installedHandler] = (
      (global as any).ErrorUtils.setGlobalHandler as jest.Mock
    ).mock.calls[0];
    await installedHandler(new Error('Non-fatal'), false);

    expect(buildExceptionPayload).not.toHaveBeenCalled();
  });

  it('restores the original handler on disable', () => {
    const previousHandler = jest.fn();
    (global as any).ErrorUtils.getGlobalHandler.mockReturnValue(
      previousHandler
    );

    manager.enable();
    manager.disable();

    const calls = ((global as any).ErrorUtils.setGlobalHandler as jest.Mock)
      .mock.calls;
    const lastCall = calls[calls.length - 1];
    expect(lastCall[0]).toBe(previousHandler);
  });

  it('drops exceptions silently after disable', async () => {
    manager.enable();

    const [installedHandler] = (
      (global as any).ErrorUtils.setGlobalHandler as jest.Mock
    ).mock.calls[0];
    manager.disable();

    await installedHandler(new Error('After stop'), true);

    expect(buildExceptionPayload).not.toHaveBeenCalled();
  });

  it('is idempotent — calling disable twice does not throw', () => {
    manager.enable();
    manager.disable();
    expect(() => manager.disable()).not.toThrow();
  });

  describe('trackError', () => {
    it('drops the error before enable', async () => {
      await manager.trackError(new Error('boom'));

      expect(signalProcessor.trackEvent).not.toHaveBeenCalled();
    });

    it('tracks a handled exception with attributes when enabled', async () => {
      manager.enable();
      const err = new Error('boom');

      await manager.trackError(err, { screen: 'Home' });

      expect(buildExceptionPayload).toHaveBeenCalledWith(err, 'handled', false);
      expect(signalProcessor.trackEvent).toHaveBeenCalledWith(
        { fake: 'payload' },
        'exception',
        123456,
        {},
        { screen: 'Home' }
      );
    });

    it('drops the error after disable', async () => {
      manager.enable();
      manager.disable();

      await manager.trackError(new Error('boom'));

      expect(signalProcessor.trackEvent).not.toHaveBeenCalled();
    });

    it('drops the error when an attribute key is invalid', async () => {
      manager.enable();

      await manager.trackError(new Error('boom'), { 'bad key': 'value' });

      expect(signalProcessor.trackEvent).not.toHaveBeenCalled();
      expect(logger.log).toHaveBeenCalledWith(
        'error',
        'Invalid attributes provided for error. Dropping the event.'
      );
    });

    it('drops the error when an attribute value is too long', async () => {
      manager.enable();

      await manager.trackError(new Error('boom'), {
        screen: 'v'.repeat(257),
      });

      expect(signalProcessor.trackEvent).not.toHaveBeenCalled();
    });

    it('logs when tracking fails', async () => {
      manager.enable();
      const failure = new Error('bridge down');
      signalProcessor.trackEvent.mockReturnValueOnce(Promise.reject(failure));

      await manager.trackError(new Error('boom'));

      expect(logger.log).toHaveBeenCalledWith(
        'error',
        'Failed to track error',
        failure
      );
    });
  });
});
