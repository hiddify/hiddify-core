using Catalog;

var sample = Api.Samples().Single();
if (sample.Key is not [0, 65535] || sample.Count != 7 || sample.Data is not [0, 128, 255])
    throw new Exception("Invalid sample");

Group[] groups = [new("你好\0🦊", [sample])];
var updated = Api.Update(groups, -9);
if (updated is not [{ Title: "你好\0🦊", Items: [{ Count: -2 }] }, { Title: "空", Items: [] }])
    throw new Exception("Invalid update");

try
{
    Api.Update([new("bad", [sample with { Key = [1] }])], 0);
    throw new Exception("Expected a fixed-length array error");
}
catch (ArgumentException) { }

var fetches = await Task.WhenAll(Enumerable.Range(0, 32).Select(i => Api.FetchAsync(groups, i)));
for (int i = 0; i < fetches.Length; i++)
    if (fetches[i][0].Items[0].Count != 7 + i || fetches[i][0].Title != groups[0].Title)
        throw new Exception("Invalid async result");

try
{
    await Api.FetchAsync([], 0);
    throw new Exception("Expected a Go error");
}
catch (GoException e) when (e.Message == "missing groups") { }

await Api.CheckAsync();

using var source = new CancellationTokenSource();
var waiting = Api.WaitAsync(source.Token);
if (!SpinWait.SpinUntil(Api.Waiting, TimeSpan.FromSeconds(5)))
    throw new Exception("Go never started waiting");
source.Cancel();
try
{
    await waiting.WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected task cancellation");
}
catch (OperationCanceledException e) when (e.CancellationToken == source.Token) { }
if (Api.Waiting() || !waiting.IsCanceled || !Api.WaitAsync(source.Token).IsCanceled)
    throw new Exception("Cancellation did not propagate");

var formatter = new Formatter();
using var store = Api.NewStore(formatter) ?? throw new Exception("Expected a store");
using var prefs = Api.NewPreferences();
prefs.Label = "最近";
prefs.Limit = 20;
store.Apply(prefs);
if (store.Label != "最近" || prefs.Limit != 20)
    throw new Exception("Invalid property values");
var title = store.Put(groups[0]);
if (title != "你好\0🦊:7" || formatter.LastTitle != title || store.Groups().Length != 1)
    throw new Exception("Invalid callback result");

using var alias = store.Find(groups[0].Title) ?? throw new Exception("Missing group");
if (!store.Same(alias) || store.Same(null) || store.Find("absent") != null)
    throw new Exception("Invalid object identity");
foreach (var copy in await store.AliasesAsync(2))
    using (copy)
        if (!store.Same(copy))
            throw new Exception("Invalid object array");

try
{
    await alias.RefreshAsync(new("invalid", []));
    throw new Exception("Expected a callback error");
}
catch (GoException e) when (e.Message == "empty group") { }

using var stop = new CancellationTokenSource();
var pending = store.WaitForUpdateAsync(stop.Token);
if (!SpinWait.SpinUntil(Api.Waiting, TimeSpan.FromSeconds(5)))
    throw new Exception("Store never started waiting");
store.Dispose();
stop.Cancel();
try
{
    await pending.WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected method cancellation");
}
catch (OperationCanceledException e) when (e.CancellationToken == stop.Token) { }

try
{
    store.Groups();
    throw new Exception("Disposed object is still usable");
}
catch (ObjectDisposedException) { }

if (Api.Choose(new Selection(alias, formatter), alias) != title)
    throw new Exception("Invalid callback references");

if (await alias.RefreshAsync(new("another", [sample])) != "another:7" ||
    formatter.LastTitle != "another:7" || alias.Groups().Length != 2)
    throw new Exception("Lost the shared store or callback");

string[] titles = Enumerable.Range(0, 8).Select(i => $"{groups[0].Title} #{i}").ToArray();
var syncResolver = new SyncResolver();
var syncResolved = await Api.ResolveAllAsync(syncResolver, titles).WaitAsync(TimeSpan.FromSeconds(5));
if (!syncResolved.SequenceEqual(titles.Select(t => $"[{t}]")))
    throw new Exception("Invalid sync async-callback result");
await Api.HoldAsync(syncResolver).WaitAsync(TimeSpan.FromSeconds(5));

try
{
    await Api.ResolveAllAsync(syncResolver, [""]).WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected a synchronous callback error");
}
catch (GoException e) when (e.Message == "sync resolve failed") { }

try
{
    await Api.ResolveAllAsync(syncResolver, ["fault"]).WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected a faulted callback task error");
}
catch (GoException e) when (e.Message == "faulted resolve") { }

using var uncanceled = new CancellationTokenSource();
try
{
    await Api.ResolveAllAsync(syncResolver, ["cancel"], uncanceled.Token).WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected a canceled callback task");
}
catch (OperationCanceledException e) when (e.CancellationToken != uncanceled.Token) { }

var resolver = new Resolver(titles.Length);
var resolved = await Api.ResolveAllAsync(resolver, titles).WaitAsync(TimeSpan.FromSeconds(5));
if (!resolved.SequenceEqual(titles.Select(t => $"[{t}]")))
    throw new Exception("Invalid async callback result");

try
{
    await Api.ResolveAllAsync(resolver, [""]).WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected an async callback error");
}
catch (GoException e) when (e.Message == "resolve failed") { }

await Api.HoldAsync(resolver).WaitAsync(TimeSpan.FromSeconds(5));

var blocking = new Resolver(1, block: true);
using var cancelHold = new CancellationTokenSource();
var held = Api.HoldAsync(blocking, cancelHold.Token);
await blocking.Started.WaitAsync(TimeSpan.FromSeconds(5));
cancelHold.Cancel();
try
{
    await held.WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected async callback cancellation");
}
catch (OperationCanceledException e) when (e.CancellationToken == cancelHold.Token) { }
await blocking.Cancelled.WaitAsync(TimeSpan.FromSeconds(5));
if (Api.Waiting() || !held.IsCanceled)
    throw new Exception("Async callback cancellation did not propagate");

var syncBlocking = new SyncBlockingResolver();
using var cancelSyncHold = new CancellationTokenSource();
var syncHeld = Api.HoldAsync(syncBlocking, cancelSyncHold.Token);
await syncBlocking.Started.WaitAsync(TimeSpan.FromSeconds(5));
cancelSyncHold.Cancel();
try
{
    await syncHeld.WaitAsync(TimeSpan.FromSeconds(5));
    throw new Exception("Expected synchronous async-callback cancellation");
}
catch (OperationCanceledException e) when (e.CancellationToken == cancelSyncHold.Token) { }
await syncBlocking.Cancelled.WaitAsync(TimeSpan.FromSeconds(5));
if (Api.Waiting() || !syncHeld.IsCanceled)
    throw new Exception("Synchronous async-callback cancellation did not propagate");

sealed class Formatter : IFormatter
{
    public string? LastTitle { get; private set; }

    public string Format(Group group)
    {
        if (group.Items.Length == 0) throw new ArgumentException("empty group");
        return $"{group.Title}:{group.Items.Single().Count}";
    }

    public void Notify(string title) => LastTitle = title;
}

sealed class Selection(Store store, IFormatter formatter) : ISelection
{
    public Store? Select(TitleIteratorRef? titles)
    {
        using (titles)
            return titles?.HasNext() == true && titles.Next() == store.Groups()[0].Title ? store : null;
    }

    public IFormatter Formatter() => formatter;
}

sealed class SyncResolver : IResolver
{
    public Task<string> ResolveAsync(string title, CancellationToken cancellationToken)
    {
        if (title.Length == 0)
            throw new InvalidOperationException("sync resolve failed");
        if (title == "fault")
            return Task.FromException<string>(new InvalidOperationException("faulted resolve"));
        if (title == "cancel")
            return Task.FromCanceled<string>(new CancellationToken(true));
        return Task.FromResult($"[{title}]");
    }

    public Task HoldAsync(CancellationToken cancellationToken) => Task.CompletedTask;
}

sealed class SyncBlockingResolver : IResolver
{
    private readonly TaskCompletionSource started = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private readonly TaskCompletionSource cancelled = new(TaskCreationOptions.RunContinuationsAsynchronously);

    public Task Started => started.Task;
    public Task Cancelled => cancelled.Task;

    public Task<string> ResolveAsync(string title, CancellationToken cancellationToken) =>
        Task.FromResult($"[{title}]");

    public Task HoldAsync(CancellationToken cancellationToken)
    {
        started.TrySetResult();
        if (!cancellationToken.WaitHandle.WaitOne(TimeSpan.FromSeconds(5)))
            throw new TimeoutException("Missed synchronous cancellation");
        cancelled.TrySetResult();
        return Task.FromCanceled(cancellationToken);
    }
}

sealed class Resolver(int barrier, bool block = false) : IResolver
{
    private int remaining = barrier;
    private readonly TaskCompletionSource gate = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private readonly TaskCompletionSource started = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private readonly TaskCompletionSource cancelled = new(TaskCreationOptions.RunContinuationsAsynchronously);

    public Task Started => started.Task;
    public Task Cancelled => cancelled.Task;

    public async Task<string> ResolveAsync(string title, CancellationToken cancellationToken)
    {
        if (title.Length == 0)
        {
            await Task.Delay(1, cancellationToken);
            throw new InvalidOperationException("resolve failed");
        }
        if (Interlocked.Decrement(ref remaining) == 0)
            gate.TrySetResult();
        else
            await gate.Task.WaitAsync(cancellationToken);
        return $"[{title}]";
    }

    public async Task HoldAsync(CancellationToken cancellationToken)
    {
        if (!block)
        {
            await Task.Delay(1, cancellationToken);
            return;
        }
        started.TrySetResult();
        try
        {
            await Task.Delay(Timeout.Infinite, cancellationToken);
            throw new Exception("Missed cancellation");
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
            cancelled.TrySetResult();
            throw;
        }
    }
}
