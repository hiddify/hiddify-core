import Catalog
import Foundation

let title = "東京\0🌙"
let item = Item(key: [3, 4], count: -5, data: Data())
let group = Group(title: title, items: samples() + [item])
let result = try update([group], -1)
precondition(result.count == 2 && result[0].title == title)
let items = result[0].items
precondition(items.count == 2)
precondition(items[0].key == [0, 65535] && items[0].count == 6 && items[0].data == Data([0, 128, 255]))
precondition(items[1].key == [3, 4] && items[1].count == -6 && items[1].data.isEmpty)
precondition(result[1].title == "空" && result[1].items.isEmpty)
precondition(group.items[0].count == 7)

let invalid = Group(title: title, items: [Item(key: [1], count: 0, data: Data())])
precondition((try? update([invalid], 0)) == nil)
do {
    _ = try update([], 0)
    fatalError("accepted an empty catalog")
} catch {
    precondition(error.localizedDescription == "missing groups")
}

try await check()

try await withThrowingTaskGroup(of: Void.self) { tasks in
    for delta in 0..<32 {
        tasks.addTask {
            let groups = try await fetch([group], delta)
            precondition(groups[0].title == title && groups[0].items[1].count == -5 + delta)
        }
    }
    try await tasks.waitForAll()
}
do {
    _ = try await fetch([], 0)
    fatalError("accepted an empty catalog")
} catch let error as CatalogError {
    precondition(error.message == "missing groups")
}
do {
    _ = try await fetch([invalid], 0)
    fatalError("accepted an invalid key")
} catch let error as CatalogError {
    precondition(error.message == "expected 2 elements")
}

func awaitBlockedCall() async {
    let deadline = ContinuousClock.now + .seconds(5)
    while !waiting() {
        precondition(ContinuousClock.now < deadline, "Go never started waiting")
        await Task.yield()
    }
}

func verifyCancellation(_ call: @escaping @Sendable () async throws -> Void) async throws {
    let request = Task { try await call() }
    await awaitBlockedCall()
    request.cancel()
    do {
        try await request.value
        fatalError("ignored task cancellation")
    } catch is CancellationError {}
    precondition(!waiting())
}

try await verifyCancellation(Catalog.wait)

struct TitleFormatter: Catalog.Formatter {
    let notifications: DispatchSemaphore

    func format(_ group: Group) throws -> String {
        guard !group.title.isEmpty else {
            throw NSError(domain: "catalog", code: 1, userInfo: [NSLocalizedDescriptionKey: "标题为空"])
        }
        return "[\(group.title)]"
    }

    func notify(_ title: String) {
        precondition(title.hasPrefix("[") && !samples().isEmpty)
        notifications.signal()
    }
}

let notifications = DispatchSemaphore(value: 0)
let store = newStore(TitleFormatter(notifications: notifications))!
precondition(store.find(title) == nil && !store.same(nil))
let formatted = try store.put(group)
precondition(formatted == "[\(title)]" && notifications.wait(timeout: .now()) == .success)
let alias = store.find(title)!
precondition(store.same(alias))
let aliases = try await store.aliases(2)
precondition(aliases.count == 2 && aliases.allSatisfy { store.same($0) })
let preferences = newPreferences()
preferences.label = title
preferences.limit = 32
store.apply(preferences)
precondition(preferences.limit == 32 && alias.label == title)

let change = Task { try await store.waitForUpdate() }
await awaitBlockedCall()
let refreshed = try await alias.refresh(group)
try await change.value
precondition(refreshed == formatted && notifications.wait(timeout: .now()) == .success)
precondition(store.groups().map(\.title) == [title, title])
do {
    _ = try await store.refresh(Group(title: "", items: []))
    fatalError("ignored callback error")
} catch let error as CatalogError {
    precondition(error.message == "标题为空")
}
try await verifyCancellation(store.waitForUpdate)

struct FirstSelection: Selection {
    let store: Store

    func select(_ titles: TitleIteratorRef?) -> Store? {
        guard let titles, titles.hasNext() else { return nil }
        return store.find(titles.next())
    }

    func formatter() -> (any Catalog.Formatter)? {
        TitleFormatter(notifications: DispatchSemaphore(value: 0))
    }
}

let selected = try choose(FirstSelection(store: store), store)
precondition(selected == formatted)

actor AsyncResolver: Resolver {
    let barrier: Int
    let block: Bool
    private var waiters: [CheckedContinuation<Void, Never>] = []
    private(set) var started = false
    private(set) var cancelled = false

    init(barrier: Int = 1, block: Bool = false) {
        self.barrier = barrier
        self.block = block
    }

    func resolve(_ title: String) async throws -> String {
        if title.isEmpty {
            try await Task.sleep(for: .milliseconds(1))
            throw NSError(domain: "catalog", code: 2, userInfo: [NSLocalizedDescriptionKey: "解析失败"])
        }
        if waiters.count + 1 < barrier {
            await withCheckedContinuation { waiters.append($0) }
        } else {
            let pending = waiters
            waiters.removeAll()
            for waiter in pending { waiter.resume() }
        }
        return "[\(title)]"
    }

    func hold() async throws {
        if !block {
            try await Task.sleep(for: .milliseconds(1))
            return
        }
        started = true
        do {
            try await Task.sleep(for: .seconds(30))
            fatalError("missed cancellation")
        } catch is CancellationError {
            cancelled = true
            throw CancellationError()
        }
    }
}

let titles = (0..<8).map { "\(title) #\($0)" }
let resolver = AsyncResolver(barrier: titles.count)
let resolved = try await resolveAll(resolver, titles)
precondition(resolved == titles.map { "[\($0)]" })
do {
    _ = try await resolveAll(resolver, [""])
    fatalError("ignored async callback error")
} catch let error as CatalogError {
    precondition(error.message == "解析失败")
}
try await hold(resolver)

let blocking = AsyncResolver(block: true)
let blocked = Task { try await hold(blocking) }
let startDeadline = ContinuousClock.now + .seconds(5)
while !(await blocking.started) {
    precondition(ContinuousClock.now < startDeadline, "callback never started")
    await Task.yield()
}
blocked.cancel()
do {
    try await blocked.value
    fatalError("ignored callback cancellation")
} catch is CancellationError {}
let cancelDeadline = ContinuousClock.now + .seconds(5)
while !(await blocking.cancelled) {
    precondition(ContinuousClock.now < cancelDeadline, "callback never received cancellation")
    await Task.yield()
}
precondition(!waiting())
