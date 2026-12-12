import Cocoa
import FlutterMacOS

class MainFlutterWindow: NSWindow {
  private var coreChannel: AppleCoreChannel?
  private var accountSessionChannel: FlutterMethodChannel?

  override func awakeFromNib() {
    let flutterViewController = FlutterViewController()
    let windowFrame = self.frame
    self.contentViewController = flutterViewController
    self.setFrame(windowFrame, display: true)

    RegisterGeneratedPlugins(registry: flutterViewController)
    let channel = FlutterMethodChannel(
      name: "dropo/account_session",
      binaryMessenger: flutterViewController.engine.binaryMessenger
    )
    channel.setMethodCallHandler(AccountSessionChannel.handle)
    accountSessionChannel = channel
    coreChannel = AppleCoreChannel(messenger: flutterViewController.engine.binaryMessenger)

    super.awakeFromNib()
  }
}
