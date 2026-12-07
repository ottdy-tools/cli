import AppKit
import Carbon
import Foundation

let diaBundleID = "company.thebrowser.dia"

enum Exit {
    static let failure: Int32 = 1
    static let usage: Int32 = 2
    static let diaNotRunning: Int32 = 3
    static let permissionDenied: Int32 = 4
    static let notFound: Int32 = 5
}

// open -W 는 앱의 종료 코드를 돌려주지 않으므로 종료 코드를 이 파일로 넘긴다.
let statusFile = ProcessInfo.processInfo.environment["DIA_TABS_CLI_STATUS_FILE"]

func finish(_ code: Int32, _ message: String? = nil) -> Never {
    if let message { FileHandle.standardError.write(Data((message + "\n").utf8)) }
    if let statusFile { try? "\(code)\n".write(toFile: statusFile, atomically: true, encoding: .utf8) }
    exit(code)
}

func emit<T: Encodable>(_ value: T) -> Never {
    let encoder = JSONEncoder()
    encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
    guard let data = try? encoder.encode(value) else { finish(Exit.failure, "JSON 을 만들지 못했습니다.") }
    FileHandle.standardOutput.write(data + Data("\n".utf8))
    finish(0)
}

enum Command {
    case dump
    case close(tabs: [String])
    case open(url: String, profile: String, focus: Bool)
    case move(tab: String, profile: String)
    case focus(tab: String)
    case setURL(tab: String, url: String)
    case window(id: String, property: String, value: Bool)
}

let usage = """
사용법: DiaTabsCLI dump
       DiaTabsCLI close <탭 id>...
       DiaTabsCLI open <http(s) 주소> <프로필 이름 또는 ''> <true|false: 탭으로 옮겨 가기>
       DiaTabsCLI move <탭 id> <프로필 이름>
       DiaTabsCLI focus <탭 id>
       DiaTabsCLI set-url <탭 id> <http(s) 주소>
       DiaTabsCLI window <창 id> minimized|zoomed|visible true|false
"""

func bool(_ text: String) -> Bool {
    switch text {
    case "true": return true
    case "false": return false
    default: finish(Exit.usage, usage)
    }
}

func webURL(_ text: String) -> String {
    guard let parts = URLComponents(string: text), ["http", "https"].contains(parts.scheme ?? ""), !(parts.host ?? "").isEmpty else {
        finish(Exit.usage, "http·https 주소만 받습니다: \(text)")
    }
    return text
}

func parse(_ args: [String]) -> Command {
    switch (args.first, args.count) {
    case ("dump", 1): return .dump
    case ("close", 2...): return .close(tabs: Array(args.dropFirst()))
    case ("open", 4): return .open(url: webURL(args[1]), profile: args[2], focus: bool(args[3]))
    case ("move", 3) where !args[2].isEmpty: return .move(tab: args[1], profile: args[2])
    case ("focus", 2): return .focus(tab: args[1])
    case ("set-url", 3): return .setURL(tab: args[1], url: webURL(args[2]))
    case ("window", 4) where ["minimized", "zoomed", "visible"].contains(args[2]):
        return .window(id: args[1], property: args[2], value: bool(args[3]))
    default: finish(Exit.usage, usage)
    }
}

let source = """
on tabColumns(c)
	tell application id "company.thebrowser.dia"
		return {id of every tab of c, title of every tab of c, URL of every tab of c, loading of every tab of c, isPinned of every tab of c, isFocused of every tab of c}
	end tell
end tabColumns

on dump()
	set out to {}
	tell application id "company.thebrowser.dia"
		repeat with wi from 1 to (count windows)
			set w to a reference to window wi
			set names to name of every profile of w
			set profileRows to {}
			repeat with pIdx from 1 to (length of names)
				set end of profileRows to {item pIdx of names, my tabColumns(a reference to profile pIdx of w)}
			end repeat
			set end of out to {id of w, name of w, name of active profile of w, minimized of w, visible of w, zoomed of w, my tabColumns(w), profileRows}
		end repeat
	end tell
	return out
end dump

on locator()
	set out to {}
	tell application id "company.thebrowser.dia"
		repeat with wi from 1 to (count windows)
			set w to a reference to window wi
			set names to name of every profile of w
			set profileRows to {}
			repeat with pIdx from 1 to (length of names)
				set end of profileRows to {item pIdx of names, id of every tab of profile pIdx of w}
			end repeat
			set end of out to {id of w, name of active profile of w, id of every tab of w, profileRows}
		end repeat
	end tell
	return out
end locator

on checkedTab(wi, pIdx, ti, tid)
	tell application id "company.thebrowser.dia"
		if pIdx is 0 then
			set t to a reference to tab ti of window wi
		else
			set t to a reference to tab ti of profile pIdx of window wi
		end if
		considering case
			if (id of t) is not tid then error "탭 위치가 바뀌었습니다. 다시 시도합니다: " & tid number 5001
		end considering
	end tell
	return t
end checkedTab

on closeTab(wi, pIdx, ti, tid)
	set t to my checkedTab(wi, pIdx, ti, tid)
	tell application id "company.thebrowser.dia" to close t
end closeTab

on focusTab(wi, pIdx, ti, tid)
	set t to my checkedTab(wi, pIdx, ti, tid)
	tell application id "company.thebrowser.dia" to focus t
end focusTab

on setTabURL(wi, pIdx, ti, tid, u)
	set t to my checkedTab(wi, pIdx, ti, tid)
	tell application id "company.thebrowser.dia" to set URL of t to u
end setTabURL

on moveTab(wi, pIdx, ti, tid, destIdx)
	set t to my checkedTab(wi, pIdx, ti, tid)
	tell application id "company.thebrowser.dia" to move t to profile destIdx of window wi
end moveTab

on makeTab(wi, u)
	tell application id "company.thebrowser.dia"
		make new tab at end of tabs of window wi with properties {URL:u}
	end tell
	return ""
end makeTab

on setWindow(wi, wid, propName, flag)
	tell application id "company.thebrowser.dia"
		set w to a reference to window wi
		considering case
			if (id of w) is not wid then error "창 순서가 바뀌었습니다. 다시 시도합니다: " & wid number 5001
		end considering
		if propName is "minimized" then
			set minimized of w to flag
		else if propName is "zoomed" then
			set zoomed of w to flag
		else if propName is "visible" then
			set visible of w to flag
		end if
	end tell
end setWindow

on activateDia()
	tell application id "company.thebrowser.dia" to activate
end activateDia
"""

struct ScriptError: Error {
    let number: Int
    let message: String
}

struct TabsChanged: Error {}

extension NSAppleEventDescriptor {
    var items: [NSAppleEventDescriptor] {
        numberOfItems == 0 ? [] : (1...numberOfItems).compactMap { atIndex($0) }
    }

    var text: String {
        if descriptorType == DescType(typeType), typeCodeValue == OSType(cMissingValue) { return "" }
        return stringValue ?? ""
    }
}

func int(_ value: Int) -> NSAppleEventDescriptor { NSAppleEventDescriptor(int32: Int32(value)) }
func str(_ value: String) -> NSAppleEventDescriptor { NSAppleEventDescriptor(string: value) }

struct Tab: Encodable {
    let id, title, url: String
    let loading, pinned, focused: Bool
}

struct Profile: Encodable {
    let name: String
    let tabs: [Tab]
}

struct Window: Encodable {
    let id: String
    let name: String
    let activeProfile: String
    let minimized, visible, zoomed: Bool
    let tabs: [Tab]
    let profiles: [Profile]
}

struct Dump: Encodable {
    let windows: [Window]
}

struct LocatedProfile {
    let index: Int
    let name: String
    let tabIDs: [String]
}

struct LocatedWindow {
    let index: Int
    let id: String
    let activeProfile: String
    let tabIDs: [String]
    let profiles: [LocatedProfile]
}

struct TabRef {
    let window, profile, tab: Int
    let id: String
    var args: [NSAppleEventDescriptor] { [int(window), int(profile), int(tab), str(id)] }
}

let script: NSAppleScript = {
    guard let script = NSAppleScript(source: source) else { finish(Exit.failure, "AppleScript 를 만들지 못했습니다.") }
    var info: NSDictionary?
    guard script.compileAndReturnError(&info) else { finish(Exit.failure, "AppleScript 를 컴파일하지 못했습니다: \(info ?? [:])") }
    return script
}()

@discardableResult
func call(_ handler: String, _ args: [NSAppleEventDescriptor] = []) throws -> NSAppleEventDescriptor {
    let event = NSAppleEventDescriptor(
        eventClass: AEEventClass(kASAppleScriptSuite), eventID: AEEventID(kASSubroutineEvent),
        targetDescriptor: .currentProcess(), returnID: AEReturnID(kAutoGenerateReturnID), transactionID: AETransactionID(kAnyTransactionID))
    event.setDescriptor(str(handler.lowercased()), forKeyword: AEKeyword(keyASSubroutineName))
    let list = NSAppleEventDescriptor.list()
    for (offset, arg) in args.enumerated() { list.insert(arg, at: offset + 1) }
    event.setParam(list, forKeyword: AEKeyword(keyDirectObject))
    var info: NSDictionary?
    let result = script.executeAppleEvent(event, error: &info)
    if let info {
        throw ScriptError(number: info[NSAppleScript.errorNumber] as? Int ?? 0, message: info[NSAppleScript.errorMessage] as? String ?? "")
    }
    return result
}

func fail(_ error: Error) -> Never {
    if error is TabsChanged { finish(Exit.failure, "탭이 바뀌는 중이라 읽지 못했습니다. 잠시 뒤 다시 실행합니다.") }
    guard let error = error as? ScriptError else { finish(Exit.failure, "\(error)") }
    switch error.number {
    case -1743:
        finish(Exit.permissionDenied, "DiaTabsCLI 에 Dia 자동화 권한이 없습니다. 시스템 설정 > 개인정보 보호 및 보안 > 자동화 > DiaTabsCLI 에서 Dia 를 켭니다.")
    case -600, -609:
        finish(Exit.diaNotRunning, "Dia 가 실행 중이 아닙니다.")
    case 5001:
        finish(Exit.notFound, error.message)
    case -1719, -1728:
        finish(Exit.failure, "탭이 바뀌는 중이라 읽지 못했습니다. 잠시 뒤 다시 실행합니다. (\(error.number): \(error.message))")
    default:
        finish(Exit.failure, "AppleScript 오류 \(error.number): \(error.message)")
    }
}

func tabs(_ columns: NSAppleEventDescriptor) throws -> [Tab] {
    let c = columns.items.map(\.items)
    guard c.count == 6, Set(c.map(\.count)).count == 1 else { throw TabsChanged() }
    return c[0].indices.map { i in
        Tab(id: c[0][i].text, title: c[1][i].text, url: c[2][i].text, loading: c[3][i].booleanValue, pinned: c[4][i].booleanValue, focused: c[5][i].booleanValue)
    }
}

func settled<T>(_ read: () throws -> T) throws -> T {
    for _ in 1...2 {
        do { return try read() } catch is TabsChanged {} catch let error as ScriptError where [-1719, -1728].contains(error.number) {}
    }
    return try read()
}

func dump() throws -> Dump {
    try settled {
        Dump(windows: try call("dump").items.map { row in
            let f = row.items
            return Window(
                id: f[0].text, name: f[1].text, activeProfile: f[2].text,
                minimized: f[3].booleanValue, visible: f[4].booleanValue, zoomed: f[5].booleanValue,
                tabs: try tabs(f[6]),
                profiles: try f[7].items.map { p in Profile(name: p.items[0].text, tabs: try tabs(p.items[1])) })
        })
    }
}

func locate() throws -> [LocatedWindow] {
    try settled {
        try call("locator").items.enumerated().map { offset, row in
            let f = row.items
            return LocatedWindow(
                index: offset + 1, id: f[0].text, activeProfile: f[1].text, tabIDs: f[2].items.map(\.text),
                profiles: f[3].items.enumerated().map { pOffset, p in
                    LocatedProfile(index: pOffset + 1, name: p.items[0].text, tabIDs: p.items[1].items.map(\.text))
                })
        }
    }
}

func allTabIDs(_ windows: [LocatedWindow]) -> Set<String> {
    Set(windows.flatMap { $0.tabIDs + $0.profiles.flatMap(\.tabIDs) })
}

func newTabID(since before: [LocatedWindow]) throws -> String {
    let known = allTabIDs(before)
    let fresh = allTabIDs(try locate()).subtracting(known)
    guard fresh.count == 1, let id = fresh.first else { finish(Exit.failure, "새 탭 id 를 가려내지 못했습니다(새 id \(fresh.count)개). list 로 확인합니다.") }
    return id
}

func find(_ id: String, in windows: [LocatedWindow]) -> TabRef? {
    for w in windows {
        if let i = w.tabIDs.firstIndex(of: id) { return TabRef(window: w.index, profile: 0, tab: i + 1, id: id) }
    }
    for w in windows {
        for p in w.profiles {
            if let i = p.tabIDs.firstIndex(of: id) { return TabRef(window: w.index, profile: p.index, tab: i + 1, id: id) }
        }
    }
    return nil
}

func require(_ id: String, in windows: [LocatedWindow]) -> TabRef {
    guard let ref = find(id, in: windows) else { finish(Exit.notFound, "없는 탭 id: \(id)") }
    return ref
}

func profileIndex(_ name: String, in window: LocatedWindow) -> Int {
    let matches = window.profiles.filter { $0.name == name }
    guard matches.count == 1 else {
        let names = window.profiles.map(\.name).joined(separator: ", ")
        finish(Exit.notFound, matches.isEmpty ? "없는 프로필: \(name) (있는 프로필: \(names))" : "이름이 같은 프로필이 여럿입니다: \(name)")
    }
    return matches[0].index
}

func run(_ command: Command) throws -> Never {
    switch command {
    case .dump:
        emit(try dump())

    case .close(let ids):
        var unique: [String] = []
        for id in ids where !unique.contains(id) { unique.append(id) }
        let windows = try locate()
        let missing = unique.filter { find($0, in: windows) == nil }
        guard missing.isEmpty else { finish(Exit.notFound, "없는 탭 id: \(missing.joined(separator: " "))") }
        var closed: [String] = []
        let refs = unique.map { require($0, in: windows) }.sorted { ($0.profile, -$0.window, -$0.tab) < ($1.profile, -$1.window, -$1.tab) }
        for planned in refs {
            let ref = planned.profile == 0 ? planned : require(planned.id, in: try locate())
            do { try call("closeTab", ref.args) } catch {
                FileHandle.standardError.write(Data("닫다가 멈췄습니다. 이미 닫은 탭: \(closed.count)개\n".utf8))
                fail(error)
            }
            closed.append(ref.id)
        }
        emit(["closed": closed])

    case .open(let url, let profile, let focus):
        let before = try locate()
        guard let front = before.first else { finish(Exit.notFound, "열린 Dia 창이 없습니다.") }
        var target = front
        var destination: Int?
        if !profile.isEmpty {
            if let window = before.first(where: { $0.activeProfile == profile }) {
                target = window
            } else {
                destination = profileIndex(profile, in: front)
            }
        }
        try call("makeTab", [int(target.index), str(url)])
        var id = try newTabID(since: before)
        if let destination {
            let made = try locate()
            try call("moveTab", require(id, in: made).args + [int(destination)])
            id = try newTabID(since: made)
        }
        if focus {
            try call("focusTab", require(id, in: try locate()).args)
            try call("activateDia")
        }
        emit(["id": id])

    case .move(let id, let profile):
        let windows = try locate()
        let ref = require(id, in: windows)
        let destination = profileIndex(profile, in: windows[ref.window - 1])
        try call("moveTab", ref.args + [int(destination)])
        emit(["moved": id, "id": try newTabID(since: windows), "profile": profile])

    case .focus(let id):
        try call("focusTab", require(id, in: try locate()).args)
        emit(["focused": id])

    case .setURL(let id, let url):
        try call("setTabURL", require(id, in: try locate()).args + [str(url)])
        emit(["id": id, "url": url])

    case .window(let id, let property, let value):
        guard let window = try locate().first(where: { $0.id == id }) else { finish(Exit.notFound, "없는 창 id: \(id)") }
        try call("setWindow", [int(window.index), str(id), str(property), NSAppleEventDescriptor(boolean: value)])
        emit(["window": id, "property": property, "value": value ? "true" : "false"])
    }
}

let command = parse(Array(CommandLine.arguments.dropFirst()))
guard !NSRunningApplication.runningApplications(withBundleIdentifier: diaBundleID).isEmpty else {
    finish(Exit.diaNotRunning, "Dia 가 실행 중이 아닙니다. dia-tabs-cli 는 Dia 를 켜지 않습니다.")
}
do { try run(command) } catch { fail(error) }
