using System;
using System.Runtime.InteropServices;
using System.Text;

namespace OpenLua
{
    public sealed class LuaException : Exception
    {
        public string Output { get; }

        public LuaException(string message, string output) : base(message)
        {
            Output = output;
        }
    }

    /// <summary>
    /// Minimal C# wrapper around the OpenLua native library.
    /// All calls must be made from the Unity main thread.
    /// </summary>
    public sealed class LuaState : IDisposable
    {
#if UNITY_IOS && !UNITY_EDITOR
        private const string Lib = "__Internal";
#else
        private const string Lib = "openlua";
#endif

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern IntPtr OpenLua_NewState();

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern void OpenLua_CloseState(IntPtr state);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern IntPtr OpenLua_DoString(
            IntPtr state,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string code,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string chunkName);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern IntPtr OpenLua_GetOutput(IntPtr state);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern void OpenLua_Free(IntPtr p);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern int OpenLua_SetGlobalString(
            IntPtr state,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string name,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string value);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern IntPtr OpenLua_GetGlobalString(
            IntPtr state,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string name);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern int OpenLua_SetGlobalNumber(
            IntPtr state,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string name,
            double value);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern double OpenLua_GetGlobalNumber(
            IntPtr state,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string name);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern int OpenLua_SetGlobalBool(
            IntPtr state,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string name,
            int value);

        [DllImport(Lib, CallingConvention = CallingConvention.Cdecl)]
        private static extern int OpenLua_GetGlobalBool(
            IntPtr state,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string name);

        private IntPtr handle;

        public LuaState()
        {
            handle = OpenLua_NewState();
            if (handle == IntPtr.Zero)
            {
                throw new InvalidOperationException("OpenLua_NewState failed");
            }
        }

        public bool IsValid => handle != IntPtr.Zero;

        /// <summary>
        /// Runs a Lua chunk. Returns everything the chunk wrote with print/io.write.
        /// Throws LuaException when the chunk fails.
        /// </summary>
        public string DoString(string code, string chunkName = "=unity")
        {
            ThrowIfDisposed();

            IntPtr errorPtr = OpenLua_DoString(handle, code, chunkName);
            IntPtr outputPtr = OpenLua_GetOutput(handle);

            string error = PtrToUtf8(errorPtr);
            string output = PtrToUtf8(outputPtr);

            if (errorPtr != IntPtr.Zero) OpenLua_Free(errorPtr);
            if (outputPtr != IntPtr.Zero) OpenLua_Free(outputPtr);

            if (error != null)
            {
                throw new LuaException(error, output);
            }
            return output;
        }

        public string GetOutput()
        {
            ThrowIfDisposed();
            IntPtr p = OpenLua_GetOutput(handle);
            string s = PtrToUtf8(p);
            if (p != IntPtr.Zero) OpenLua_Free(p);
            return s;
        }

        public void SetGlobalString(string name, string value)
        {
            ThrowIfDisposed();
            OpenLua_SetGlobalString(handle, name, value);
        }

        public string GetGlobalString(string name)
        {
            ThrowIfDisposed();
            IntPtr p = OpenLua_GetGlobalString(handle, name);
            string s = PtrToUtf8(p);
            if (p != IntPtr.Zero) OpenLua_Free(p);
            return s;
        }

        public void SetGlobalNumber(string name, double value)
        {
            ThrowIfDisposed();
            OpenLua_SetGlobalNumber(handle, name, value);
        }

        public double GetGlobalNumber(string name)
        {
            ThrowIfDisposed();
            return OpenLua_GetGlobalNumber(handle, name);
        }

        public void SetGlobalBool(string name, bool value)
        {
            ThrowIfDisposed();
            OpenLua_SetGlobalBool(handle, name, value ? 1 : 0);
        }

        public bool? GetGlobalBool(string name)
        {
            ThrowIfDisposed();
            int v = OpenLua_GetGlobalBool(handle, name);
            if (v < 0) return null;
            return v != 0;
        }

        public void Dispose()
        {
            if (handle != IntPtr.Zero)
            {
                OpenLua_CloseState(handle);
                handle = IntPtr.Zero;
            }
            GC.SuppressFinalize(this);
        }

        private void ThrowIfDisposed()
        {
            if (handle == IntPtr.Zero)
            {
                throw new ObjectDisposedException(nameof(LuaState));
            }
        }

        private static string PtrToUtf8(IntPtr p)
        {
            if (p == IntPtr.Zero) return null;

            int len = 0;
            while (Marshal.ReadByte(p, len) != 0) len++;
            if (len == 0) return string.Empty;

            byte[] bytes = new byte[len];
            Marshal.Copy(p, bytes, 0, len);
            return Encoding.UTF8.GetString(bytes);
        }
    }
}
