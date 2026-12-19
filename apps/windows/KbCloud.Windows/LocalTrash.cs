using System.IO;
using System.Runtime.InteropServices;
using KbCloud.Client.Sync;

namespace KbCloud.Windows;

/// <summary>
/// Where the sync puts local files it replaces or deletes. On fixed drives: the Windows Recycle Bin
/// (SHFileOperation with FOF_ALLOWUNDO). Removable and network drives may have no Recycle Bin, and there
/// "allow undo" silently deletes for good, so the file is moved to a ".kbcloud-trash" folder inside the
/// synced folder instead (never synced). Nothing is ever deleted permanently.
/// </summary>
internal sealed class LocalTrash(string syncRoot) : ILocalTrash
{
    public void Delete(string fullPath, bool isDir)
    {
        var drive = new DriveInfo(Path.GetPathRoot(Path.GetFullPath(fullPath))!);
        if (drive.DriveType == DriveType.Fixed && ToRecycleBin(fullPath))
        {
            return;
        }
        var rel = Path.GetRelativePath(syncRoot, fullPath);
        var target = Path.Combine(syncRoot, SyncEngine.LocalTrashFolder, DateTime.Now.ToString("yyyy-MM-dd HHmmss", System.Globalization.CultureInfo.InvariantCulture), rel);
        Directory.CreateDirectory(Path.GetDirectoryName(target)!);
        if (isDir)
        {
            Directory.Move(fullPath, target);
        }
        else
        {
            File.Move(fullPath, target);
        }
    }

    private static bool ToRecycleBin(string path)
    {
        var op = new ShFileOp
        {
            Func = FoDelete,
            From = path + "\0\0", // double-NUL terminated list
            Flags = FofAllowUndo | FofNoConfirmation | FofNoErrorUi | FofSilent,
        };
        return SHFileOperationW(ref op) == 0 && !op.AnyOperationsAborted && !Path.Exists(path);
    }

    private const uint FoDelete = 3;
    private const ushort FofSilent = 0x4, FofNoConfirmation = 0x10, FofAllowUndo = 0x40, FofNoErrorUi = 0x400;

    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    private struct ShFileOp
    {
        public IntPtr Hwnd;
        public uint Func;
        [MarshalAs(UnmanagedType.LPWStr)] public string From;
        [MarshalAs(UnmanagedType.LPWStr)] public string? To;
        public ushort Flags;
        [MarshalAs(UnmanagedType.Bool)] public bool AnyOperationsAborted;
        public IntPtr NameMappings;
        [MarshalAs(UnmanagedType.LPWStr)] public string? ProgressTitle;
    }

#pragma warning disable SYSLIB1054 // a struct with strings: classic marshalling is the simple, documented form here
    [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
    private static extern int SHFileOperationW(ref ShFileOp op);
#pragma warning restore SYSLIB1054
}
