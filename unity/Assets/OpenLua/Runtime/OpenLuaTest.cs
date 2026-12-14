using UnityEngine;

namespace OpenLua.Samples
{
    public sealed class OpenLuaTest : MonoBehaviour
    {
        private LuaState lua;

        private void Start()
        {
            lua = new LuaState();
            lua.SetGlobalString("who", "Unity");

            string output = lua.DoString(@"
                print('hello ' .. who)
                answer = 6 * 7
            ");
            Debug.Log(output);

            Debug.Log("answer = " + lua.GetGlobalNumber("answer"));
        }

        private void OnDestroy()
        {
            if (lua != null)
            {
                lua.Dispose();
                lua = null;
            }
        }
    }
}
