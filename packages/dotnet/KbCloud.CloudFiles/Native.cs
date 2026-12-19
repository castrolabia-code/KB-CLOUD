using System.Runtime.InteropServices;
using System.Runtime.Versioning;
using KbCloud.Client.Drive;
using Microsoft.Win32.SafeHandles;
using Windows.Win32;
using Windows.Win32.Foundation;
using Windows.Win32.Storage.CloudFilters;
using Windows.Win32.Storage.FileSystem;

namespace KbCloud.CloudFiles;

/// <summary>Whether this Windows can host the drive, and why not.</summary>
public sealed record DriveSupport(bool Supported, string? Reason, uint Build = 0)
{
    /// <summary>
    /// Asks cldapi.dll for the platform version. Windows editions stripped of the Cloud Files
    /// filter (some "lite" builds) have no cldapi.dll or answer with an error: the drive is then
    /// unavailable and the synced folders remain the way to keep files on this PC.
    /// </summary>
    public static DriveSupport Check()
    {
        if (!OperatingSystem.IsWindowsVersionAtLeast(10, 0, 16299))
        {
            return new(false, "windows-too-old");
        }
        try
        {
            var hr = PInvoke.CfGetPlatformInfo(out var info);
            return hr.Succeeded ? new(true, null, info.BuildNumber) : new(false, $"cldapi:0x{hr.Value:X8}");
        }
        catch (DllNotFoundException)
        {
            return new(false, "cldapi-missing");
        }
        catch (EntryPointNotFoundException)
        {
            return new(false, "cldapi-missing");
        }
    }
}

/// <summary>Cloud Files state of one local file or folder of the drive.</summary>
internal sealed record PlaceholderState(bool IsPlaceholder, bool InSync, bool Partial, bool PartiallyOnDisk, bool Pinned, DriveIdentity? Identity);

[SupportedOSPlatform("windows10.0.16299")]
internal static class Native
{
    private const uint ReadAttributes = (uint)FILE_ACCESS_RIGHTS.FILE_READ_ATTRIBUTES;
    private const uint WriteAccess = (uint)(FILE_ACCESS_RIGHTS.FILE_READ_ATTRIBUTES | FILE_ACCESS_RIGHTS.FILE_WRITE_DATA | FILE_ACCESS_RIGHTS.FILE_WRITE_ATTRIBUTES);

    public static readonly NTSTATUS Success = NTSTATUS.STATUS_SUCCESS;
    public static readonly NTSTATUS Offline = NTSTATUS.STATUS_CLOUD_FILE_NETWORK_UNAVAILABLE;
    public static readonly NTSTATUS Failed = NTSTATUS.STATUS_CLOUD_FILE_UNSUCCESSFUL;
    public static readonly NTSTATUS Denied = NTSTATUS.STATUS_CLOUD_FILE_ACCESS_DENIED;
    public static readonly NTSTATUS Canceled = NTSTATUS.STATUS_CLOUD_FILE_REQUEST_CANCELED;

    public static bool Ok(NTSTATUS s) => s.Value >= 0;

    /// <summary>Opens a file or folder without reading its data (so a placeholder is not downloaded).</summary>
    public static SafeFileHandle Open(string path, bool write)
    {
        var h = PInvoke.CreateFile(path, write ? WriteAccess : ReadAttributes,
            FILE_SHARE_MODE.FILE_SHARE_READ | FILE_SHARE_MODE.FILE_SHARE_WRITE | FILE_SHARE_MODE.FILE_SHARE_DELETE,
            null, FILE_CREATION_DISPOSITION.OPEN_EXISTING, FILE_FLAGS_AND_ATTRIBUTES.FILE_FLAG_BACKUP_SEMANTICS, null);
        if (h.IsInvalid)
        {
            var err = Marshal.GetLastPInvokeError();
            h.Dispose();
            throw new IOException($"cannot open {path} (error {err})", HResultFromWin32(err));
        }
        return h;
    }

    private static int HResultFromWin32(int err) => err <= 0 ? err : (int)(((uint)err & 0xFFFF) | 0x80070000);

    public static void Check(HRESULT hr, string what)
    {
        if (hr.Failed)
        {
            throw new IOException($"{what} failed (0x{hr.Value:X8})", hr.Value);
        }
    }

    public static unsafe PlaceholderState State(string path)
    {
        using var h = Open(path, write: false);
        FILE_ATTRIBUTE_TAG_INFO tag;
        if (!PInvoke.GetFileInformationByHandleEx(new HANDLE(h.DangerousGetHandle().ToPointer()), FILE_INFO_BY_HANDLE_CLASS.FileAttributeTagInfo, &tag, (uint)sizeof(FILE_ATTRIBUTE_TAG_INFO)))
        {
            throw new IOException($"cannot read the state of {path} (error {Marshal.GetLastPInvokeError()})");
        }
        var st = PInvoke.CfGetPlaceholderStateFromFileInfo(&tag, FILE_INFO_BY_HANDLE_CLASS.FileAttributeTagInfo);
        if (st == CF_PLACEHOLDER_STATE.CF_PLACEHOLDER_STATE_INVALID || !st.HasFlag(CF_PLACEHOLDER_STATE.CF_PLACEHOLDER_STATE_PLACEHOLDER))
        {
            return new(false, false, false, false, false, null);
        }
        Span<byte> buf = stackalloc byte[256];
        DriveIdentity? id = null;
        var pinned = false;
        if (PInvoke.CfGetPlaceholderInfo(h, CF_PLACEHOLDER_INFO_CLASS.CF_PLACEHOLDER_INFO_BASIC, buf, out _).Succeeded)
        {
            fixed (byte* p = buf)
            {
                var info = (CF_PLACEHOLDER_BASIC_INFO*)p;
                pinned = info->PinState == CF_PIN_STATE.CF_PIN_STATE_PINNED;
                var idLen = (int)info->FileIdentityLength;
                var offset = (int)((byte*)&info->FileIdentity - p);
                if (idLen > 0 && offset + idLen <= buf.Length)
                {
                    id = DriveIdentity.From(buf.Slice(offset, idLen));
                }
            }
        }
        return new(true,
            st.HasFlag(CF_PLACEHOLDER_STATE.CF_PLACEHOLDER_STATE_IN_SYNC),
            st.HasFlag(CF_PLACEHOLDER_STATE.CF_PLACEHOLDER_STATE_PARTIAL),
            st.HasFlag(CF_PLACEHOLDER_STATE.CF_PLACEHOLDER_STATE_PARTIALLY_ON_DISK),
            pinned, id);
    }

    public static CF_FS_METADATA Metadata(bool dir, DateTimeOffset modified, long size)
    {
        var ft = modified.UtcDateTime.ToFileTimeUtc();
        return new CF_FS_METADATA
        {
            BasicInfo = new FILE_BASIC_INFO
            {
                CreationTime = ft,
                LastAccessTime = ft,
                LastWriteTime = ft,
                ChangeTime = ft,
                FileAttributes = (uint)(dir ? FILE_FLAGS_AND_ATTRIBUTES.FILE_ATTRIBUTE_DIRECTORY : FILE_FLAGS_AND_ATTRIBUTES.FILE_ATTRIBUTE_NORMAL),
            },
            FileSize = dir ? 0 : size,
        };
    }

    /// <summary>Turns a file or folder the user made into a placeholder that matches the server.</summary>
    public static void Convert(string path, DriveIdentity? id)
    {
        using var h = Open(path, write: true);
        Check(PInvoke.CfConvertToPlaceholder(h, (id ?? DriveIdentity.Folder).ToBytes(), CF_CONVERT_FLAGS.CF_CONVERT_FLAG_MARK_IN_SYNC), "CfConvertToPlaceholder");
    }

    /// <summary>Marks an uploaded placeholder in sync with its new server version.</summary>
    public static void MarkInSync(string path, DriveIdentity id)
    {
        using var h = Open(path, write: true);
        Check(PInvoke.CfUpdatePlaceholder(h, null, id.ToBytes(), default, CF_UPDATE_FLAGS.CF_UPDATE_FLAG_MARK_IN_SYNC), "CfUpdatePlaceholder");
    }

    /// <summary>Points a placeholder at a newer server version and drops its local data.</summary>
    public static void Replace(string path, FileEntryInfo e)
    {
        using var h = Open(path, write: true);
        var meta = Metadata(false, e.Modified, e.Size);
        Check(PInvoke.CfUpdatePlaceholder(h, meta, e.Identity.ToBytes(), default,
            CF_UPDATE_FLAGS.CF_UPDATE_FLAG_VERIFY_IN_SYNC | CF_UPDATE_FLAGS.CF_UPDATE_FLAG_MARK_IN_SYNC | CF_UPDATE_FLAGS.CF_UPDATE_FLAG_DEHYDRATE), "CfUpdatePlaceholder");
    }

    /// <summary>Drops the local data of an in-sync file; it is downloaded again when opened.</summary>
    public static void Dehydrate(string path)
    {
        using var h = Open(path, write: true);
        // VERIFY_IN_SYNC: Windows refuses if the file was edited after it was checked, so no edit is dropped.
        Check(PInvoke.CfUpdatePlaceholder(h, null, default, default, CF_UPDATE_FLAGS.CF_UPDATE_FLAG_VERIFY_IN_SYNC | CF_UPDATE_FLAGS.CF_UPDATE_FLAG_DEHYDRATE), "CfUpdatePlaceholder");
    }

    /// <summary>Creates placeholders in <paramref name="dir"/>; existing names are left as they are.</summary>
    /// <returns>The call's result and how many entries were processed, for the trace.</returns>
    /// <returns>The call's result, entries processed and the first per-entry failure, for the trace.</returns>
    public static unsafe (int Hr, uint Done, int FirstEntryError) Create(string dir, IReadOnlyList<PlaceholderSpec> items)
    {
        if (items.Count == 0)
        {
            return (0, 0, 0);
        }
        using var batch = new PlaceholderBatch(items);
        var hr = PInvoke.CfCreatePlaceholders(dir, batch.Span, CF_CREATE_FLAGS.CF_CREATE_FLAG_NONE, out var done);
        // Per-entry failures are not errors: a name that already exists stays untouched.
        var first = batch.Array.Select(i => i.Result.Value).FirstOrDefault(r => r < 0);
        return (hr.Value, done, first);
    }
}

/// <summary>A server version as the drive records it.</summary>
internal readonly record struct FileEntryInfo(DateTimeOffset Modified, long Size)
{
    public DriveIdentity Identity => new(Modified.UtcTicks, Size);
}

/// <summary>One placeholder to create.</summary>
internal sealed record PlaceholderSpec(string Name, bool IsDir, DateTimeOffset Modified, long Size)
{
    // Windows refuses placeholders without an identity (ERROR_CLOUD_FILE_INVALID_REQUEST), folders included.
    public DriveIdentity Identity => IsDir ? DriveIdentity.Folder : new DriveIdentity(Modified.UtcTicks, Size);
}

/// <summary>Native memory for a CF_PLACEHOLDER_CREATE_INFO array, freed on dispose.</summary>
[SupportedOSPlatform("windows10.0.16299")]
internal sealed unsafe class PlaceholderBatch : IDisposable
{
    private readonly CF_PLACEHOLDER_CREATE_INFO[] _infos;
    private readonly List<IntPtr> _allocs = [];

    public PlaceholderBatch(IReadOnlyList<PlaceholderSpec> items)
    {
        _infos = new CF_PLACEHOLDER_CREATE_INFO[items.Count];
        for (var i = 0; i < items.Count; i++)
        {
            var it = items[i];
            var name = Marshal.StringToHGlobalUni(it.Name);
            _allocs.Add(name);
            var info = new CF_PLACEHOLDER_CREATE_INFO
            {
                RelativeFileName = new PCWSTR((char*)name),
                FsMetadata = Native.Metadata(it.IsDir, it.Modified, it.Size),
                // Files are created in sync and without data; folders are listed when first opened.
                Flags = CF_PLACEHOLDER_CREATE_FLAGS.CF_PLACEHOLDER_CREATE_FLAG_MARK_IN_SYNC,
            };
            {
                var bytes = it.Identity.ToBytes();
                var mem = Marshal.AllocHGlobal(bytes.Length);
                _allocs.Add(mem);
                Marshal.Copy(bytes, 0, mem, bytes.Length);
                info.FileIdentity = mem.ToPointer();
                info.FileIdentityLength = (uint)bytes.Length;
            }
            _infos[i] = info;
        }
    }

    public int Count => _infos.Length;

    public ReadOnlySpan<CF_PLACEHOLDER_CREATE_INFO> Span => _infos;

    public CF_PLACEHOLDER_CREATE_INFO[] Array => _infos;

    public void Dispose()
    {
        foreach (var p in _allocs)
        {
            Marshal.FreeHGlobal(p);
        }
        _allocs.Clear();
    }
}
