import ffi.catalog.Formatter
import ffi.catalog.GoException
import ffi.catalog.Group
import ffi.catalog.Item
import ffi.catalog.Resolver
import ffi.catalog.Selection
import ffi.catalog.Store
import ffi.catalog.TitleIteratorRef
import ffi.catalog.check as checkContext
import ffi.catalog.choose
import ffi.catalog.fetch
import ffi.catalog.hold
import ffi.catalog.newPreferences
import ffi.catalog.newStore
import ffi.catalog.resolveAll
import ffi.catalog.samples
import ffi.catalog.update
import ffi.catalog.wait
import ffi.catalog.waiting
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

fun main() = runBlocking {
    val title = "東京\u0000🌙"
    val item = Item(listOf(3u, 4u), -5, byteArrayOf())
    val group = Group(title, samples() + item)
    val result = update(listOf(group), -1)
    check(result.size == 2 && result[0].title == title)
    val items = result[0].items
    check(items.size == 2)
    check(items[0].key == listOf<UShort>(0u, 65535u) && items[0].count == 6L)
    check(items[0].data.contentEquals(byteArrayOf(0, -128, -1)))
    check(items[1].count == -6L && items[1].data.isEmpty())
    check(result[1] == Group("空", emptyList()))
    check(group.items[0].count == 7L)

    val invalid = Group(title, listOf(item.copy(key = listOf(1u))))
    check(runCatching { update(listOf(invalid), 0) }.exceptionOrNull() is IllegalArgumentException)
    val error = runCatching { update(emptyList(), 0) }.exceptionOrNull()
    check(error is GoException && error.message == "missing groups")
    checkContext()

    withTimeout(10_000) {
        val calls = List(32) { i -> async { fetch(listOf(group), i.toLong()) } }
        calls.awaitAll().forEachIndexed { i, value ->
            check(value[0].items[0].count == 7L + i && value[0].title == title)
        }
        val failure = runCatching { fetch(emptyList(), 0) }.exceptionOrNull()
        check(failure is GoException && failure.message == "missing groups")

        lateinit var store: Store
        val notifications = mutableListOf<String>()
        val formatter = object : Formatter {
            override fun format(group: Group): String {
                require(group.items.isNotEmpty()) { "空\u0000🌙" }
                return "${group.title} #${store.groups().size}"
            }

            override fun notify(title: String) {
                notifications.add(title)
            }
        }
        store = checkNotNull(newStore(formatter))
        store.use {
            newPreferences().use { prefs ->
                prefs.label = title
                prefs.limit = 42
                store.apply(prefs)
                check(store.label == title && prefs.limit == 42)
            }
            check(store.put(group) == "$title #0")
            check(store.refresh(group) == "$title #1")
            check(notifications == listOf("$title #0", "$title #1"))
            val rejected = runCatching { store.refresh(Group(title, emptyList())) }.exceptionOrNull()
            check(rejected is GoException && rejected.message == "空\u0000🌙")
            check(store.find("unknown") == null && !store.same(null))
            checkNotNull(store.find(title)).use { copy ->
                check(store.same(copy))
                check(copy.groups().size == 2)
            }
            val selection = object : Selection {
                override fun formatter(): Formatter = formatter
                override fun select(titles: TitleIteratorRef?): Store {
                    checkNotNull(titles).use { check(it.hasNext() && it.next() == title) }
                    return store
                }
            }
            check(choose(selection, store) == "$title #2")
            val aliases = store.aliases(2)
            check(aliases.size == 2)
            aliases.forEach { alias -> checkNotNull(alias).use { check(store.same(it)) } }
            val pending = launch { store.waitForUpdate() }
            while (!waiting()) delay(1)
            pending.cancelAndJoin()
            while (waiting()) delay(1)
            check(store.groups().size == 2)
        }
        check(runCatching { store.groups() }.exceptionOrNull() is IllegalStateException)

        val waiter = launch { wait() }
        while (!waiting()) delay(1)
        waiter.cancelAndJoin()
        while (waiting()) delay(1)

        val barrier = 8
        val remaining = AtomicInteger(barrier)
        val gate = CompletableDeferred<Unit>()
        val started = CompletableDeferred<Unit>()
        val cancelled = CompletableDeferred<Unit>()
        val blockHold = AtomicBoolean(false)
        val resolver = object : Resolver {
            override suspend fun resolve(title: String): String {
                if (title.isEmpty()) {
                    delay(1)
                    throw IllegalArgumentException("空\u0000🌙")
                }
                if (remaining.decrementAndGet() == 0) {
                    gate.complete(Unit)
                } else {
                    gate.await()
                }
                return "[$title]"
            }

            override suspend fun hold() {
                if (!blockHold.get()) {
                    delay(1)
                    return
                }
                started.complete(Unit)
                try {
                    awaitCancellation()
                } catch (e: CancellationException) {
                    cancelled.complete(Unit)
                    throw e
                }
            }
        }
        val titles = List(barrier) { "$title #$it" }
        check(resolveAll(resolver, titles) == titles.map { "[$it]" })
        val asyncError = runCatching { resolveAll(resolver, listOf("")) }.exceptionOrNull()
        check(asyncError is GoException && asyncError.message == "空\u0000🌙")
        hold(resolver)
        blockHold.set(true)
        val blocked = launch { hold(resolver) }
        started.await()
        blocked.cancelAndJoin()
        cancelled.await()
        while (waiting()) delay(1)
    }
}
