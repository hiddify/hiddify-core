package bind

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/sagernet/sing/common"
)

const csharpHandles = `    internal sealed class _ObjectHandle : SafeHandle
    {
        internal _ObjectHandle(ulong id) : base(0, true) => SetHandle((nint)id);
        public override bool IsInvalid => handle == 0;

        protected override bool ReleaseHandle()
        {
            _Native.ReleaseObject((ulong)handle);
            return true;
        }
    }

    internal readonly ref struct _Lease
    {
        private readonly _ObjectHandle? owner;
        internal ulong Id => owner is null ? 0 : (ulong)owner.DangerousGetHandle();

        internal _Lease(_ObjectHandle? owner)
        {
            this.owner = owner;
            bool added = false;
            owner?.DangerousAddRef(ref added);
        }

        public void Dispose() => owner?.DangerousRelease();
    }

`

func (m *module) csharpObject(b *bytes.Buffer, v *value) {
	methods := common.Filter(m.functions, func(f function) bool { return f.receiver == v })
	dispose := "public void Dispose"
	setters := make(map[string]function)
	for _, f := range methods {
		if f.name == "Dispose" || f.property == "Dispose" {
			dispose = "void IDisposable.Dispose"
		}
		if f.property != "" && f.result == nil {
			setters[f.property] = f
		}
	}
	fmt.Fprintf(b, `
public sealed unsafe class %[1]s : IDisposable
{
    private _ObjectHandle? owner;
    internal %[1]s(ulong id) => owner = new(id);
    internal _ObjectHandle _Handle => Volatile.Read(ref owner) ?? throw new ObjectDisposedException(nameof(%[1]s));
    %[2]s() => Interlocked.Exchange(ref owner, null)?.Dispose();
`, v.name, dispose)
	for _, f := range methods {
		if f.property == "" || f.property == v.name {
			f.csharpFunction(b)
		} else if f.result != nil {
			fmt.Fprintf(b, "\n    public %s %s\n    {\n", f.csharpResult(), f.property)
			f.csharpAccessor(b)
			setters[f.property].csharpAccessor(b)
			b.WriteString("    }\n")
		}
	}
	b.WriteString("}\n")
}

func (f function) csharpAccessor(b *bytes.Buffer) {
	accessor := "get"
	if f.result == nil {
		accessor = "set"
	}
	fmt.Fprintf(b, "        %s\n        {\n", accessor)
	var body bytes.Buffer
	f.csharpBody(&body, []string{"value"})
	for line := range strings.Lines(body.String()) {
		b.WriteString("    ")
		b.WriteString(line)
	}
	b.WriteString("        }\n")
}

const csharpCallbacks = `    internal readonly ref struct _Registration
    {
        internal readonly ulong Id;

        internal _Registration(object target, delegate* unmanaged[Cdecl]<nint, int, byte*, nuint, _Native.Result*, void> dispatch)
        {
            ArgumentNullException.ThrowIfNull(target);
            var handle = GCHandle.Alloc(target);
            try
            {
                Id = _Native.CreateCallback(GCHandle.ToIntPtr(handle), dispatch);
            }
            catch
            {
                handle.Free();
                throw;
            }
        }

        public void Dispose() => _Native.ReleaseCallback(Id);
    }

    private static _Native.Result Reply(ReadOnlySpan<byte> bytes, int status = 0)
    {
        byte* data = bytes.IsEmpty ? null : _Native.Allocate((nuint)bytes.Length);
        bytes.CopyTo(new Span<byte>(data, bytes.Length));
        return new(data, (nuint)bytes.Length, status);
    }

    private static _Native.Result Transfer(ulong id) => Reply(new ReadOnlySpan<byte>(&id, sizeof(ulong)));

    private static int ErrorStatus(Exception error) =>
        error switch { OperationCanceledException => 2, TimeoutException => 3, _ => 1 };

    private static _Native.Result Failure(Exception error)
    {
        int status = ErrorStatus(error);
        try
        {
            return Reply(Encoding.UTF8.GetBytes(error.Message), status);
        }
        catch
        {
            return new(null, 0, status);
        }
    }

`

const csharpAsyncCallbacks = `    private sealed class _PendingCallback
    {
        private readonly CancellationTokenSource source = new();
        private int active = 1;

        internal CancellationToken Token => source.Token;

        internal void Cancel()
        {
            while (true)
            {
                int current = Volatile.Read(ref active);
                if (current == 0) return;
                if (Interlocked.CompareExchange(ref active, current + 1, current) == current) break;
            }
            try
            {
                source.Cancel();
            }
            catch
            {
            }
            finally
            {
                Release();
            }
        }

        internal void Release()
        {
            if (Interlocked.Decrement(ref active) == 0)
                source.Dispose();
        }
    }

    private static readonly ConcurrentDictionary<ulong, _PendingCallback> _PendingCallbacks = new();

    private static void CancelCallback(ulong id)
    {
        if (_PendingCallbacks.TryRemove(id, out var pending))
            pending.Cancel();
    }

    private static void CompleteFailure(ulong id, Exception error)
    {
        int status = ErrorStatus(error);
        byte[] message = [];
        try
        {
            if (error.Message is { Length: > 0 } text)
                message = Encoding.UTF8.GetBytes(text);
        }
        catch
        {
        }
        fixed (byte* data = message)
            _Native.CompleteCallback(id, data, (nuint)message.Length, status);
    }

    private static void StartCallback(ulong id, Func<CancellationToken, Task> start, Action<ulong, Task>? complete = null)
    {
        var pending = new _PendingCallback();
        _PendingCallbacks[id] = pending;
        try
        {
            ThreadPool.UnsafeQueueUserWorkItem(static state =>
            {
                var (callId, callPending, callStart, callComplete) = state;
                Task task;
                try
                {
                    callPending.Token.ThrowIfCancellationRequested();
                    task = callStart(callPending.Token) ?? throw new InvalidOperationException("Callback returned null task");
                    if (!task.IsCompleted)
                    {
                        _ = task.ContinueWith(
                            static (completed, continuationState) =>
                            {
                                var (finishId, finishPending, finishComplete) = ((ulong, _PendingCallback, Action<ulong, Task>?))continuationState!;
                                FinishCallback(finishId, finishPending, completed, finishComplete);
                            },
                            (callId, callPending, callComplete),
                            CancellationToken.None,
                            TaskContinuationOptions.None,
                            TaskScheduler.Default);
                        return;
                    }
                }
                catch (Exception error)
                {
                    task = Task.FromException(error);
                }
                FinishCallback(callId, callPending, task, callComplete);
            }, (id, pending, start, complete), preferLocal: false);
        }
        catch
        {
            _PendingCallbacks.TryRemove(id, out _);
            pending.Release();
            throw;
        }
    }

    private static void FinishCallback(ulong id, _PendingCallback pending, Task task, Action<ulong, Task>? complete)
    {
        _PendingCallbacks.TryRemove(id, out _);
        pending.Release();
        try
        {
            task.GetAwaiter().GetResult();
            if (complete is not null)
                complete(id, task);
            else
                _Native.CompleteCallback(id, null, 0, 0);
        }
        catch (Exception error)
        {
            CompleteFailure(id, error);
        }
    }

`

func (v *value) csharpDispatch(b *bytes.Buffer) {
	hasAsync := slices.ContainsFunc(v.methods, func(f function) bool { return f.async })
	fmt.Fprintf(b, `    [UnmanagedCallersOnly(CallConvs = [typeof(CallConvCdecl)])]
    internal static void _Dispatch%d(nint user, int method, byte* data, nuint size, _Native.Result* result)
    {
`, v.id)
	if hasAsync {
		b.WriteString(`        if (method == -2)
        {
            if (data != null && size >= sizeof(ulong))
                CancelCallback(MemoryMarshal.Read<ulong>(new ReadOnlySpan<byte>(data, sizeof(ulong))));
            return;
        }
`)
	}
	fmt.Fprintf(b, `        var handle = GCHandle.FromIntPtr(user);
        if (method == -1)
        {
            handle.Free();
            return;
        }
        try
        {
            var target = (%s)handle.Target!;
            var input = new _Output(new(data, size));
            switch (method)
            {
`, v.csharpType())
	for i, method := range v.methods {
		fmt.Fprintf(b, "                case %d:\n", i)
		if method.async {
			b.WriteString("                {\n                    ulong id = input.ReadId();\n")
			var args []string
			for j, p := range method.params {
				fmt.Fprintf(b, "                    var a%d = input.Read%d();\n", j, p.typ.id)
				args = append(args, fmt.Sprintf("a%d", j))
			}
			args = append(args, "token")
			call := fmt.Sprintf("token => target.%s(%s)", method.csharpName(), strings.Join(args, ", "))
			switch {
			case method.result == nil:
				fmt.Fprintf(b, "                    StartCallback(id, %s);\n                    return;\n                }\n", call)
			case method.result.object:
				fmt.Fprintf(b, `                    StartCallback(id, %s, static (callId, completed) =>
                    {
                        var value = ((%s)completed).Result;
                        ulong transfer;
                        using (var lease = new _Lease(value?._Handle))
                            transfer = lease.Id == 0 ? 0 : _Native.RetainObject(lease.Id);
                        if (_Native.CompleteCallback(callId, (byte*)&transfer, sizeof(ulong), 0) == 0 && transfer != 0)
                            _Native.ReleaseObject(transfer);
                    });
                    return;
                }
`, call, method.csharpResult())
			case method.result.callback:
				fmt.Fprintf(b, `                    StartCallback(id, %s, static (callId, completed) =>
                    {
                        var value = ((%s)completed).Result;
                        ulong transfer = value is null ? 0 : new _Registration(value, &_Dispatch%d).Id;
                        if (_Native.CompleteCallback(callId, (byte*)&transfer, sizeof(ulong), 0) == 0 && transfer != 0)
                            _Native.ReleaseCallback(transfer);
                    });
                    return;
                }
`, call, method.csharpResult(), method.result.id)
			default:
				fmt.Fprintf(b, `                    StartCallback(id, %s, static (callId, completed) =>
                    {
                        var output = new _Input();
                        output.Write%d(((%s)completed).Result);
                        fixed (byte* payload = output.Bytes)
                            _Native.CompleteCallback(callId, payload, (nuint)output.Bytes.Length, 0);
                    });
                    return;
                }
`, call, method.result.id, method.csharpResult())
			}
			continue
		}
		args := common.Map(method.params, func(p field) string { return fmt.Sprintf("input.Read%d()", p.typ.id) })
		call := fmt.Sprintf("target.%s(%s)", method.csharpName(), strings.Join(args, ", "))
		switch {
		case method.result == nil:
			fmt.Fprintf(b, "                    %s;\n                    return;\n", call)
		case method.result.object:
			fmt.Fprintf(b, `                {
                    using var lease = new _Lease(%s?._Handle);
                    *result = Transfer(lease.Id == 0 ? 0 : _Native.RetainObject(lease.Id));
                    return;
                }
`, call)
		case method.result.callback:
			fmt.Fprintf(b, `                {
                    var value = %s;
                    *result = Transfer(value is null ? 0 : new _Registration(value, &_Dispatch%d).Id);
                    return;
                }
`, call, method.result.id)
		default:
			fmt.Fprintf(b, `                {
                    var output = new _Input();
                    output.Write%d(%s);
                    *result = Reply(output.Bytes);
                    return;
                }
`, method.result.id, call)
		}
	}
	b.WriteString(`                default: throw new ArgumentOutOfRangeException(nameof(method));
            }
        }
        catch (Exception error)
        {
            *result = Failure(error);
        }
    }

`)
}
