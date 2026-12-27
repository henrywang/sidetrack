import AppKit
import ServiceManagement
import UniformTypeIdentifiers

struct Failure: LocalizedError {
    let errorDescription: String?
    init(_ text: String) { errorDescription = text }
}

@discardableResult
func run(_ program: String, _ arguments: [String], path: String? = nil) throws -> Data {
    let process = Process()
    process.executableURL = URL(fileURLWithPath: program)
    process.arguments = arguments
    var environment = ProcessInfo.processInfo.environment
    environment["SIDETRACK_KEY"] = nil // the menu is the person, never an agent
    if let path { environment["PATH"] = path }
    process.environment = environment
    process.standardInput = FileHandle.nullDevice
    let output = Pipe(), problems = Pipe()
    process.standardOutput = output
    process.standardError = problems
    try process.run()
    let data = output.fileHandleForReading.readDataToEndOfFile()
    let text = String(decoding: problems.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
    process.waitUntilExit()
    guard process.terminationStatus == 0 else {
        throw Failure(text.trimmingCharacters(in: .whitespacesAndNewlines))
    }
    return data
}

enum Status {
    case starting, running, stopped, portTaken

    var text: String {
        switch self {
        case .starting: "Starting"
        case .running: "Running"
        case .stopped: "Stopped"
        case .portTaken: "Another app is using port \(Sidetrack.port)"
        }
    }
}

// Trial builds are called "dev". They never replace anything, but a release replaces them.
func isNewer(_ version: String, than old: String) -> Bool {
    func numbers(_ text: String) -> [Int]? {
        let parts = text.drop { $0 == "v" }.split(separator: ".", omittingEmptySubsequences: false).map { Int($0) }
        return parts.contains(nil) ? nil : parts.compactMap { $0 }
    }
    guard let new = numbers(version) else { return false }
    guard let old = numbers(old) else { return true }
    return old.lexicographicallyPrecedes(new)
}

enum Sidetrack {
    // Tests set these, so they never touch the real server.
    static let testLabel = ProcessInfo.processInfo.environment["SIDETRACK_TEST_LABEL"]
    static let port = ProcessInfo.processInfo.environment["SIDETRACK_TEST_PORT"] ?? "4747"

    static let label = testLabel ?? "local.sidetrack"
    static let service = "gui/\(getuid())/\(label)"
    static let address = "http://localhost:\(port)"
    static let bundled = Bundle.main.bundlePath + "/Contents/Helpers/sidetrack"
    static let loginFile = ProcessInfo.processInfo.environment["SIDETRACK_TEST_FILE"]
        ?? NSHomeDirectory() + "/Library/LaunchAgents/\(label).plist"

    static let installed = NSHomeDirectory() + "/.local/bin/sidetrack"
    private static let installing = NSLock()
    private static var quitting = false

    // Every command can upgrade the database, so use the same copy as the server.
    static var program: String {
        testLabel == nil && FileManager.default.isExecutableFile(atPath: installed) ? installed : bundled
    }

    static func status() async -> Status {
        var request = URLRequest(url: URL(string: address)!)
        request.timeoutInterval = 3
        request.cachePolicy = .reloadIgnoringLocalCacheData
        do {
            let (page, _) = try await URLSession.shared.data(for: request)
            return String(decoding: page, as: UTF8.self).contains("<title>Sidetrack</title>") ? .running : .portTaken
        } catch let error as URLError where error.code == .cannotConnectToHost {
            return .stopped
        } catch {
            return .portTaken
        }
    }

    static func needsYou() throws -> Int {
        let data = try run(program, ["now", "--json"])
        let groups = try JSONSerialization.jsonObject(with: data) as? [String: [Any]] ?? [:]
        return (groups["Needs you"]?.count ?? 0) + (groups["Ended sprints"]?.count ?? 0)
    }

    // Unloading also cancels a start that macOS is holding back. The login file stays.
    static func stop() throws {
        installing.lock() // an install that's still going would start the server again
        defer { installing.unlock() }
        quitting = true
        try run("/bin/launchctl", ["bootout", service])
    }

    static func start() async throws {
        if (try? run("/bin/launchctl", ["print", service])) != nil {
            try run("/bin/launchctl", ["kickstart", service])
            return
        }
        // Right after a quit, macOS can need a moment to let go of the old copy.
        for _ in 0..<10 {
            if (try? run("/bin/launchctl", ["bootstrap", "gui/\(getuid())", loginFile])) != nil { return }
            try await Task.sleep(for: .milliseconds(400))
        }
        try run("/bin/launchctl", ["bootstrap", "gui/\(getuid())", loginFile])
    }

    static func install(port: String = port) throws -> String {
        guard testLabel == nil else { throw Failure("A test never installs Sidetrack.") }
        let path = terminalPath()
        installing.lock()
        defer { installing.unlock() }
        guard !quitting else { throw Failure("Sidetrack is quitting.") }
        return String(decoding: try run(bundled, ["install", "--port", port], path: path), as: UTF8.self)
    }

    // A newer app brings a newer server and st with it.
    static func update() throws {
        guard testLabel == nil, FileManager.default.isExecutableFile(atPath: installed),
              isNewer(try version(of: bundled), than: try version(of: installed)) else { return }
        _ = try install(port: installedPort())
    }

    private static func version(of program: String) throws -> String {
        let words = String(decoding: try run(program, ["version"]), as: UTF8.self).split(separator: " ")
        guard words.count > 1 else { throw Failure("\(program) doesn't say which version it is.") }
        return String(words[1])
    }

    // Installing writes the login file again, so keep the port that was chosen before.
    private static func installedPort() throws -> String {
        let data = try Data(contentsOf: URL(fileURLWithPath: loginFile))
        let file = try PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any]
        let arguments = file?["ProgramArguments"] as? [String] ?? []
        guard let flag = arguments.firstIndex(of: "--port"), flag + 1 < arguments.count else { return port }
        return arguments[flag + 1]
    }

    // Apps don't get the PATH that Terminal has. Install needs it to spot another st command.
    static func terminalPath() -> String? {
        let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
        guard let data = try? run(shell, ["-lic", "/usr/bin/printf '\\nPATH=%s\\n' \"$PATH\""]) else { return nil }
        let line = String(decoding: data, as: UTF8.self).split(separator: "\n").last { $0.hasPrefix("PATH=") }
        return line.map { String($0.dropFirst(5)) }
    }

    static func backup(to file: URL) throws {
        // st never overwrites a file, but the save window has already asked about that.
        let fresh = file.deletingLastPathComponent().appendingPathComponent(".sidetrack-\(UUID().uuidString).db")
        defer { try? FileManager.default.removeItem(at: fresh) }
        try run(program, ["backup", fresh.path])
        if FileManager.default.fileExists(atPath: file.path) {
            _ = try FileManager.default.replaceItemAt(file, withItemAt: fresh)
        } else {
            try FileManager.default.moveItem(at: fresh, to: file)
        }
    }
}

struct Release: Decodable {
    struct File: Decodable { let name: String; let browser_download_url: URL }
    let tag_name: String
    let assets: [File]
    var version: String { String(tag_name.drop { $0 == "v" }) }
}

enum Update {
    static let page = URL(string: "https://github.com/henrywang/sidetrack/releases")!
    static let current = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? ""

    static func latest() async throws -> Release {
        let request = URLRequest(url: URL(string: "https://api.github.com/repos/henrywang/sidetrack/releases/latest")!, cachePolicy: .reloadIgnoringLocalCacheData)
        let (data, answer) = try await URLSession.shared.data(for: request)
        try check(answer)
        return try JSONDecoder().decode(Release.self, from: data)
    }

    private static func check(_ answer: URLResponse) throws {
        guard let code = (answer as? HTTPURLResponse)?.statusCode, code != 200 else { return }
        throw Failure("GitHub answered with error \(code). Try again later.")
    }

    // Puts the new app where this one is. The running copy keeps working until it quits.
    static func install(_ release: Release) async throws {
        let app = Bundle.main.bundleURL
        let folder = app.deletingLastPathComponent().path
        guard !app.path.contains("/AppTranslocation/"), FileManager.default.isWritableFile(atPath: folder) else {
            throw Failure("Sidetrack can't replace itself here. Move it to your Applications folder, open it there and try again.")
        }
        guard let file = release.assets.first(where: { $0.name == "sidetrack-mac-app-arm64.zip" }) else {
            throw Failure("Version \(release.version) has no Mac app yet. Try again later.")
        }
        let team = try ownTeam()
        let (download, answer) = try await URLSession.shared.download(from: file.browser_download_url)
        defer { try? FileManager.default.removeItem(at: download) }
        try check(answer)
        let work = try FileManager.default.url(for: .itemReplacementDirectory, in: .userDomainMask, appropriateFor: app, create: true)
        defer { try? FileManager.default.removeItem(at: work) }
        try run("/usr/bin/ditto", ["-x", "-k", download.path, work.path])
        let new = work.appendingPathComponent("Sidetrack.app")
        try verify(new, team: team, version: release.version)
        _ = try FileManager.default.replaceItemAt(app, withItemAt: new)
    }

    // Only an app from the same developer, checked by Apple, may replace this one.
    static func verify(_ app: URL, team: String, version: String) throws {
        let rule = "anchor apple generic and certificate leaf[subject.OU] = \"\(team)\" and identifier \"io.github.henrywang.sidetrack\""
        do {
            try run("/usr/bin/codesign", ["--verify", "--deep", "--strict", "-R=\(rule)", app.path])
            try run("/usr/sbin/spctl", ["--assess", "--type", "execute", app.path])
        } catch {
            throw Failure("The download isn't signed by Sidetrack's developer, so it wasn't installed.\n\n\(error.localizedDescription)")
        }
        let info = NSDictionary(contentsOf: app.appendingPathComponent("Contents/Info.plist"))
        guard info?["CFBundleShortVersionString"] as? String == version else {
            throw Failure("The download isn't version \(version), so it wasn't installed.")
        }
    }

    private static func ownTeam() throws -> String {
        var code: SecStaticCode?
        var info: CFDictionary?
        guard SecStaticCodeCreateWithPath(Bundle.main.bundleURL as CFURL, [], &code) == errSecSuccess, let code,
              SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess,
              let team = (info as? [String: Any])?[kSecCodeInfoTeamIdentifier as String] as? String else {
            throw Failure("This copy was built on a computer and isn't signed, so it can't update itself. Download the app from the releases page.")
        }
        return team
    }

    // Waits for this copy to quit, so the new one is the only one.
    static func reopen() throws {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/sh")
        process.arguments = ["-c", "while kill -0 \"$1\" 2>/dev/null; do sleep 0.2; done; exec /usr/bin/open \"$2\"", "sh", "\(getpid())", Bundle.main.bundlePath]
        try process.run()
    }
}

@MainActor
final class MenuController: NSObject, NSApplicationDelegate, NSMenuDelegate {
    private let statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    private let header = NSMenuItem()
    private let needs = NSMenuItem(title: "", action: #selector(openNow), keyEquivalent: "")
    private let open = NSMenuItem(title: "Open Sidetrack", action: #selector(openSidetrack), keyEquivalent: "o")
    private let updates = NSMenuItem(title: "Check for Updates…", action: #selector(checkForUpdates), keyEquivalent: "")
    private var status = Status.starting
    private var refreshing = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        statusItem.button?.image = Self.menuBarIcon()
        statusItem.button?.imagePosition = .imageLeading
        statusItem.menu = makeMenu()
        show(.starting, count: 0)
        startAtLogin()
        Task {
            await startServer()
            while true {
                await refresh()
                try? await Task.sleep(for: .seconds(15))
            }
        }
    }

    func menuWillOpen(_ menu: NSMenu) {
        if status != .starting { Task { await refresh() } }
    }

    private func makeMenu() -> NSMenu {
        let menu = NSMenu()
        menu.delegate = self
        menu.autoenablesItems = false

        header.image = Self.roundIcon()
        header.submenu = NSMenu()
        header.submenu?.autoenablesItems = false
        let address = NSMenuItem(title: "localhost:\(Sidetrack.port)", action: #selector(copyAddress), keyEquivalent: "")
        address.image = NSImage(systemSymbolName: "doc.on.doc", accessibilityDescription: "Copy address")
        header.submenu?.items = [address]
        #if compiler(>=6.4) // Xcode 26 doesn't know this setting
        if #available(macOS 27, *) { // it hides menu images unless asked
            header.preferredImageVisibility = .visible
            address.preferredImageVisibility = .visible
        }
        #endif

        let version = NSMenuItem(title: "Version \(Update.current)", action: nil, keyEquivalent: "")
        version.isEnabled = false

        menu.items = [
            header, .separator(),
            version, .separator(),
            needs, open, .separator(),
            NSMenuItem(title: "Back Up…", action: #selector(backUp), keyEquivalent: ""),
            updates, .separator(),
            NSMenuItem(title: "Quit Sidetrack", action: #selector(quit), keyEquivalent: "q"),
        ]
        for item in menu.items + (header.submenu?.items ?? []) where item.action != nil { item.target = self }
        return menu
    }

    private func refresh() async {
        if refreshing { return }
        refreshing = true
        defer { refreshing = false }
        let now = await Sidetrack.status()
        let count = now == .running ? await Task.detached { (try? Sidetrack.needsYou()) ?? 0 }.value : 0
        show(now, count: count)
    }

    private func show(_ status: Status, count: Int) {
        self.status = status
        let color: NSColor = switch status {
        case .running: .systemGreen
        case .portTaken: .systemOrange
        case .starting, .stopped: .systemGray
        }
        let lines = NSMutableParagraphStyle()
        lines.paragraphSpacing = 2
        let small = NSFont.systemFont(ofSize: 12)
        let dot = NSTextAttachment()
        dot.image = Self.dot(color)
        dot.bounds = NSRect(x: 0, y: (small.capHeight - 7) / 2, width: 7, height: 7)
        let title = NSMutableAttributedString(string: "Sidetrack\n", attributes: [.font: NSFont.systemFont(ofSize: 13, weight: .semibold)])
        title.append(NSAttributedString(attachment: dot))
        title.append(NSAttributedString(string: "\u{2002}\(status.text)", attributes: [.font: small, .foregroundColor: NSColor.secondaryLabelColor]))
        title.addAttribute(.paragraphStyle, value: lines, range: NSRange(location: 0, length: title.length))
        header.attributedTitle = title
        header.setAccessibilityLabel("Sidetrack, \(status.text)")

        open.isEnabled = status == .running
        needs.isHidden = count == 0
        needs.title = count == 1 ? "1 thing needs you" : "\(count) things need you"
        statusItem.button?.title = count == 0 ? "" : " \(count)"
        statusItem.button?.appearsDisabled = status == .stopped
        statusItem.button?.setAccessibilityLabel(count == 0 ? "Sidetrack, \(status.text)" : "Sidetrack, \(needs.title)")
    }

    private func startServer() async {
        if Sidetrack.testLabel == nil && !FileManager.default.fileExists(atPath: Sidetrack.loginFile) {
            do {
                let message = try await Task.detached { try Sidetrack.install() }.value
                tell("Sidetrack is ready", message.trimmingCharacters(in: .whitespacesAndNewlines))
                await waitForServer()
            } catch {
                tell("Sidetrack couldn't be installed", error.localizedDescription)
            }
            return
        }
        var updateProblem: Error?
        do { try await Task.detached { try Sidetrack.update() }.value } catch { updateProblem = error }
        do {
            // A failed update can leave the server stopped, so this comes before any message.
            if await Sidetrack.status() == .stopped {
                try await Task.detached { try await Sidetrack.start() }.value
            }
            await waitForServer()
        } catch {
            tell("Sidetrack couldn't be started", error.localizedDescription)
        }
        if let updateProblem {
            tell("Sidetrack couldn't be updated", updateProblem.localizedDescription)
        }
    }

    private func waitForServer() async {
        for _ in 0..<20 where await Sidetrack.status() == .stopped {
            try? await Task.sleep(for: .milliseconds(250))
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        guard status != .portTaken else { return }
        do { try Sidetrack.stop() } catch { NSLog("Sidetrack couldn't be stopped: %@", error.localizedDescription) }
    }

    // Once only, so turning it off in System Settings lasts. A trial copy outside Applications is left out.
    private func startAtLogin() {
        let done = "startsAtLogin"
        let folders = ["/Applications/", NSHomeDirectory() + "/Applications/"]
        guard !UserDefaults.standard.bool(forKey: done), folders.contains(where: Bundle.main.bundlePath.hasPrefix) else { return }
        do {
            try SMAppService.mainApp.register()
            UserDefaults.standard.set(true, forKey: done)
        } catch {
            NSLog("Sidetrack's menu can't start at login: %@", error.localizedDescription)
        }
    }

    @objc private func backUp() {
        NSApp.activate(ignoringOtherApps: true)
        let panel = NSSavePanel()
        panel.message = "This one file holds all your tasks and settings."
        panel.nameFieldStringValue = "Sidetrack \(Date.now.formatted(.iso8601.year().month().day())).db"
        panel.allowedContentTypes = [UTType(filenameExtension: "db") ?? .data]
        guard panel.runModal() == .OK, let file = panel.url else { return }
        Task {
            do {
                try await Task.detached { try Sidetrack.backup(to: file) }.value
                NSWorkspace.shared.activateFileViewerSelecting([file])
            } catch {
                tell("The backup wasn't saved", error.localizedDescription)
            }
        }
    }

    @objc private func checkForUpdates() {
        updates.isEnabled = false
        updates.title = "Checking for Updates…"
        Task {
            await update()
            updates.title = "Check for Updates…"
            updates.isEnabled = true
        }
    }

    private func update() async {
        let release: Release
        do { release = try await Update.latest() } catch {
            offerPage("Sidetrack couldn't check for updates", error.localizedDescription)
            return
        }
        guard isNewer(release.version, than: Update.current) else {
            tell("You have the newest version", "Sidetrack \(Update.current)")
            return
        }
        guard ask("Sidetrack \(release.version) is available", "You have \(Update.current). Sidetrack will close and open again. Your tasks stay.", "Update", "Not Now") else { return }
        updates.title = "Downloading \(release.version)…"
        do {
            try await Task.detached { try await Update.install(release) }.value
            try Update.reopen()
        } catch {
            offerPage("Sidetrack wasn't updated", error.localizedDescription)
            return
        }
        NSApp.terminate(nil)
    }

    private func offerPage(_ title: String, _ text: String) {
        if ask(title, text, "Open Releases Page", "Close") { NSWorkspace.shared.open(Update.page) }
    }

    private func ask(_ title: String, _ text: String, _ yes: String, _ no: String) -> Bool {
        NSApp.activate(ignoringOtherApps: true)
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = text
        alert.addButton(withTitle: yes)
        alert.addButton(withTitle: no)
        return alert.runModal() == .alertFirstButtonReturn
    }

    private func tell(_ title: String, _ text: String) {
        NSApp.activate(ignoringOtherApps: true)
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = text
        alert.runModal()
    }

    @objc private func copyAddress() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(Sidetrack.address, forType: .string)
    }

    @objc private func openSidetrack() { NSWorkspace.shared.open(URL(string: Sidetrack.address)!) }
    @objc private func openNow() { NSWorkspace.shared.open(URL(string: Sidetrack.address + "/#/now")!) }
    @objc private func quit() { NSApp.terminate(nil) }

    private static func roundIcon() -> NSImage {
        // Not applicationIconImage: macOS restyles that one and adds a margin.
        let icon = NSImage(named: "Sidetrack")!
        return NSImage(size: NSSize(width: 32, height: 32), flipped: false) { area in
            NSBezierPath(ovalIn: area).addClip()
            icon.draw(in: area)
            return true
        }
    }

    private static func dot(_ color: NSColor) -> NSImage {
        NSImage(size: NSSize(width: 7, height: 7), flipped: false) { area in
            color.setFill()
            NSBezierPath(ovalIn: area).fill()
            return true
        }
    }

    // The shape from web/public/icon-small.svg, without its background: macOS colors it.
    private static func menuBarIcon() -> NSImage {
        let image = NSImage(size: NSSize(width: 18, height: 18), flipped: true) { _ in
            let scale = AffineTransform(m11: 0.2, m12: 0, m21: 0, m22: 0.2, tX: -1.3, tY: 0.2)
            func at(_ x: Double, _ y: Double) -> NSPoint { NSPoint(x: x, y: y) }
            let track = NSBezierPath()
            track.move(to: at(20, 78))
            track.line(to: at(50, 78))
            track.curve(to: at(50, 51), controlPoint1: at(76, 78), controlPoint2: at(76, 51))
            track.curve(to: at(50, 24), controlPoint1: at(24, 51), controlPoint2: at(24, 24))
            track.line(to: at(62, 24))
            track.transform(using: scale)
            track.lineWidth = 2.2
            track.lineCapStyle = .round
            track.stroke()
            let dot = NSBezierPath(ovalIn: NSRect(x: 57, y: 8, width: 32, height: 32))
            dot.transform(using: scale)
            dot.fill()
            return true
        }
        image.isTemplate = true
        return image
    }
}

MainActor.assumeIsolated {
    let controller = MenuController()
    NSApplication.shared.delegate = controller
    NSApplication.shared.run()
}
