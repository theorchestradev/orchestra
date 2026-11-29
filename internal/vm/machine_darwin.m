//go:build darwin && arm64

#import <Virtualization/Virtualization.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

// A minimal Virtualization.framework binding for the bot's computer. Every call into the
// virtual machine runs on its own serial queue, as the framework requires.

@interface OrchestraComputer : NSObject
@property(strong) VZVirtualMachine *machine;
@property(strong) dispatch_queue_t queue;
@end
@implementation OrchestraComputer
@end

static char *copyMessage(NSError *error, const char *fallback) {
  const char *text = error ? error.localizedDescription.UTF8String : fallback;
  return strdup(text ? text : fallback);
}

char *orchestraComputerCreate(const char *kernel, const char *initrd, const char *commandLine, const char *disk,
                              int cpus, unsigned long long memory, int console, void **out) {
  @autoreleasepool {
    VZLinuxBootLoader *loader =
        [[VZLinuxBootLoader alloc] initWithKernelURL:[NSURL fileURLWithPath:@(kernel)]];
    loader.initialRamdiskURL = [NSURL fileURLWithPath:@(initrd)];
    loader.commandLine = @(commandLine);

    VZVirtualMachineConfiguration *config = [[VZVirtualMachineConfiguration alloc] init];
    config.bootLoader = loader;
    config.CPUCount = cpus;
    config.memorySize = memory;

    NSFileHandle *output = [[NSFileHandle alloc] initWithFileDescriptor:console closeOnDealloc:YES];
    VZVirtioConsoleDeviceSerialPortConfiguration *serial = [[VZVirtioConsoleDeviceSerialPortConfiguration alloc] init];
    serial.attachment = [[VZFileHandleSerialPortAttachment alloc] initWithFileHandleForReading:nil
                                                                          fileHandleForWriting:output];
    config.serialPorts = @[ serial ];

    NSError *error = nil;
    VZDiskImageStorageDeviceAttachment *storage =
        [[VZDiskImageStorageDeviceAttachment alloc] initWithURL:[NSURL fileURLWithPath:@(disk)]
                                                       readOnly:NO
                                                          error:&error];
    if (!storage) return copyMessage(error, "The computer's disk is unreadable.");
    config.storageDevices = @[ [[VZVirtioBlockDeviceConfiguration alloc] initWithAttachment:storage] ];

    VZVirtioNetworkDeviceConfiguration *network = [[VZVirtioNetworkDeviceConfiguration alloc] init];
    network.attachment = [[VZNATNetworkDeviceAttachment alloc] init];
    network.MACAddress = [VZMACAddress randomLocallyAdministeredAddress];
    config.networkDevices = @[ network ];
    config.entropyDevices = @[ [[VZVirtioEntropyDeviceConfiguration alloc] init] ];
    config.socketDevices = @[ [[VZVirtioSocketDeviceConfiguration alloc] init] ];

    if (![config validateWithError:&error]) {
      return copyMessage(error, "The virtual machine configuration is invalid.");
    }
    OrchestraComputer *computer = [OrchestraComputer new];
    computer.queue = dispatch_queue_create("dev.theorchestra.computer", DISPATCH_QUEUE_SERIAL);
    __block VZVirtualMachine *machine = nil;
    dispatch_sync(computer.queue, ^{
      machine = [[VZVirtualMachine alloc] initWithConfiguration:config queue:computer.queue];
    });
    computer.machine = machine;
    *out = (__bridge_retained void *)computer;
    return NULL;
  }
}

char *orchestraComputerStart(void *handle) {
  OrchestraComputer *computer = (__bridge OrchestraComputer *)handle;
  dispatch_semaphore_t done = dispatch_semaphore_create(0);
  __block char *message = NULL;
  dispatch_async(computer.queue, ^{
    [computer.machine startWithCompletionHandler:^(NSError *error) {
      if (error) message = copyMessage(error, "The virtual machine did not start.");
      dispatch_semaphore_signal(done);
    }];
  });
  dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
  return message;
}

// orchestraComputerRunning reports whether the machine is still starting, running or paused.
int orchestraComputerRunning(void *handle) {
  OrchestraComputer *computer = (__bridge OrchestraComputer *)handle;
  __block VZVirtualMachineState state;
  dispatch_sync(computer.queue, ^{
    state = computer.machine.state;
  });
  return state != VZVirtualMachineStateStopped && state != VZVirtualMachineStateError;
}

int orchestraComputerRequestStop(void *handle) {
  OrchestraComputer *computer = (__bridge OrchestraComputer *)handle;
  __block BOOL requested = NO;
  dispatch_sync(computer.queue, ^{
    if (computer.machine.canRequestStop) requested = [computer.machine requestStopWithError:nil];
  });
  return requested;
}

void orchestraComputerStop(void *handle) {
  OrchestraComputer *computer = (__bridge OrchestraComputer *)handle;
  dispatch_semaphore_t done = dispatch_semaphore_create(0);
  dispatch_async(computer.queue, ^{
    if (!computer.machine.canStop) {
      dispatch_semaphore_signal(done);
      return;
    }
    [computer.machine stopWithCompletionHandler:^(NSError *error) {
      dispatch_semaphore_signal(done);
    }];
  });
  dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 10 * NSEC_PER_SEC));
}

// orchestraComputerConnect opens a vsock connection and returns a file descriptor the caller
// owns, or -1 with a message.
int orchestraComputerConnect(void *handle, unsigned int port, char **message) {
  OrchestraComputer *computer = (__bridge OrchestraComputer *)handle;
  dispatch_semaphore_t done = dispatch_semaphore_create(0);
  __block int fd = -1;
  __block char *failure = NULL;
  dispatch_async(computer.queue, ^{
    VZVirtioSocketDevice *device = (VZVirtioSocketDevice *)computer.machine.socketDevices.firstObject;
    if (!device) {
      failure = strdup("The virtual machine has no socket device.");
      dispatch_semaphore_signal(done);
      return;
    }
    [device connectToPort:port
        completionHandler:^(VZVirtioSocketConnection *connection, NSError *error) {
          if (connection) {
            fd = dup(connection.fileDescriptor);
            [connection close];
          } else {
            failure = copyMessage(error, "Could not connect to the virtual machine.");
          }
          dispatch_semaphore_signal(done);
        }];
  });
  if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC)) != 0) {
    *message = strdup("Connecting to the virtual machine timed out.");
    return -1;
  }
  *message = failure;
  return fd;
}

void orchestraComputerRelease(void *handle) {
  OrchestraComputer *computer = (__bridge_transfer OrchestraComputer *)handle;
  computer = nil;
}
