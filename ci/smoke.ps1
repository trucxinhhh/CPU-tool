# Runs the real exe on a Windows desktop, checks how the bar behaves and takes screenshots.
param([string]$Exe, [string]$Out)
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force $Out | Out-Null
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
Add-Type @'
using System; using System.Runtime.InteropServices; using System.Text;
public static class W {
  public struct RECT { public int L, T, R, B; } public struct PT { public int X, Y; }
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr FindWindow(string c, string t);
  // PowerShell passes $null to a string parameter as "", which would only match windows with an empty title.
  public static IntPtr Find(string c, string t) { return FindWindow(c == "" ? null : c, t == "" ? null : t); }
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern IntPtr GetWindowLongPtr(IntPtr h, int i);
  [DllImport("user32.dll")] public static extern IntPtr GetWindow(IntPtr h, uint c);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern IntPtr WindowFromPoint(PT p);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern uint GetDpiForWindow(IntPtr h);
  public static bool Above(IntPtr a, IntPtr b) { for (var h = GetWindow(a, 2); h != IntPtr.Zero; h = GetWindow(h, 2)) if (h == b) return true; return false; }
}
'@
[W]::SetProcessDPIAware() | Out-Null
$failed = 0
function Check($name, $ok) { if ($ok) { "PASS  $name" } else { "FAIL  $name"; $script:failed++ } }
function Shot($name) {
  $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  $g.CopyFromScreen($b.X, $b.Y, 0, 0, $bmp.Size)
  $bmp.Save("$Out\$name.png"); $g.Dispose(); $bmp.Dispose()
}
$cfg = "$env:APPDATA\CPU-tool\config.json"
function Launch($json) {
  Get-Process CPU-tool -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep 1
  Remove-Item $cfg -ErrorAction SilentlyContinue
  if ($json) { New-Item -ItemType Directory -Force (Split-Path $cfg) | Out-Null; [IO.File]::WriteAllText($cfg, $json) }
  $p = Start-Process $Exe -PassThru
  Start-Sleep 5
  return $p
}
function Click($h, $x, $y) {
  $k = $script:scale
  [W]::PostMessage($h, 0x201, [IntPtr]1, [IntPtr]([int]($y * $k) * 65536 + [int]($x * $k))) | Out-Null
  Start-Sleep -Milliseconds 700
}

# 1. First start opens the settings.
$p = Launch $null
$bar = [W]::Find('CPUToolBar', $null); $set = [W]::Find('CPUToolSettings', $null)
Check 'bar is visible on first start' ([W]::IsWindowVisible($bar))
Check 'settings open on first start' ($set -ne [IntPtr]::Zero)
$r = New-Object W+RECT; [W]::GetWindowRect($set, [ref]$r) | Out-Null
$script:scale = [W]::GetDpiForWindow($set) / 96
"screen $([System.Windows.Forms.Screen]::PrimaryScreen.Bounds) settings $($r.R-$r.L)x$($r.B-$r.T)"
Shot 'settings-ram'
Click $set 340 362; Shot 'settings-close-dialog'
[W]::PostMessage($set, 0x100, [IntPtr]27, [IntPtr]::Zero) | Out-Null; Start-Sleep -Milliseconds 500
Click $set 100 86; Shot 'settings-bar'
Click $set 100 134; Shot 'settings-alert'
[W]::PostMessage($set, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null; Start-Sleep 1
Check 'settings close' ([W]::Find('CPUToolSettings', $null) -eq [IntPtr]::Zero)
Check 'app keeps running' (-not $p.HasExited)

# 2. A second start only opens the settings of the first copy.
$p2 = Start-Process $Exe -PassThru; Start-Sleep 2
Check 'second copy exits' $p2.HasExited
$set = [W]::Find('CPUToolSettings', $null)
Check 'second start opens settings' ($set -ne [IntPtr]::Zero)
[W]::PostMessage($set, 0x10, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null

# 2b. Starting with Windows: the entry of 1.1.0 is upgraded, the sign-in task opens the app, a late Run entry stays quiet.
$run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$task = 'CPU-tool ' + [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
if (-not (Test-Path $run)) { New-Item $run | Out-Null }
Set-ItemProperty $run 'CPU-tool' "`"$Exe`""
Launch '{"show":true,"pos":1,"font":1,"bg":1,"opacity":60,"interval":2,"alertAt":90}' | Out-Null
Check 'startup entry is upgraded' ((Get-ItemProperty $run).'CPU-tool' -eq "`"$Exe`" --autostart")
$t = Get-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue
Check 'sign-in task exists' ($null -ne $t)
Get-Process CPU-tool | Stop-Process -Force; Start-Sleep 1
Start-ScheduledTask -TaskName $task; Start-Sleep 5
Check 'sign-in task shows the bar' ([W]::IsWindowVisible([W]::Find('CPUToolBar', $null)))
Check 'sign-in task opens no settings' ([W]::Find('CPUToolSettings', $null) -eq [IntPtr]::Zero)
$late = Start-Process $Exe '--autostart' -PassThru; Start-Sleep 2
Check 'late Run entry exits quietly' ($late.HasExited -and [W]::Find('CPUToolSettings', $null) -eq [IntPtr]::Zero)
# Most people are not administrators, so see whether a standard user may create the same task.
$pw = ConvertTo-SecureString ('Aa1!' + [guid]::NewGuid()) -AsPlainText -Force
$u = New-LocalUser cputooltest -Password $pw
$xml = "$env:PUBLIC\cputooltest.xml"
# The export names the account where the app wrote its SID, so replace every UserId whatever its form.
(Export-ScheduledTask -TaskName $task) -replace '<UserId>[^<]*</UserId>', "<UserId>$($u.SID.Value)</UserId>" -replace '<URI>[^<]*</URI>', '' | Set-Content $xml -Encoding Unicode
$c = Start-Process schtasks.exe "/Create /F /TN `"CPU-tool $($u.SID.Value)`" /XML $xml" -Credential (New-Object PSCredential 'cputooltest', $pw) -WorkingDirectory C:\ -PassThru -Wait -WindowStyle Hidden -RedirectStandardError "$Out\standard-user.txt"
"standard user creates the task: exit code $($c.ExitCode) $(Get-Content "$Out\standard-user.txt" -Raw)"
Check 'standard user can create the task' ($null -ne (Get-ScheduledTask -TaskName "CPU-tool $($u.SID.Value)" -ErrorAction SilentlyContinue))
Unregister-ScheduledTask -TaskName $task -Confirm:$false
Remove-ItemProperty $run 'CPU-tool'

# 3. Every style above a maximised window, with clicks going through.
$form = Start-Process powershell -PassThru -WindowStyle Hidden -ArgumentList '-Command', "Add-Type -AssemblyName System.Windows.Forms; `$f = New-Object Windows.Forms.Form; `$f.Text='Cover'; `$f.WindowState='Maximized'; `$f.TopMost=`$true; `$f.BackColor='White'; [Windows.Forms.Application]::Run(`$f)"
Start-Sleep 5
$n = 0
foreach ($bg in 0, 1, 2) { foreach ($v in 'false', 'true') {
  $pos = if ($v -eq 'true') { 2 } else { 1 }
  $p = Launch "{`"show`":true,`"vertical`":$v,`"pos`":$pos,`"font`":1,`"bg`":$bg,`"allDisks`":true,`"diskBusy`":false,`"interval`":2,`"alert`":true,`"alertAt`":90}"
  $bar = [W]::Find('CPUToolBar', $null); $cover = [W]::Find($null, 'Cover')
  [W]::GetWindowRect($bar, [ref]$r) | Out-Null
  $pt = New-Object W+PT; $pt.X = [int](($r.L + $r.R) / 2); $pt.Y = [int](($r.T + $r.B) / 2)
  $tag = "bg$bg-vertical-$v"
  "$tag bar $($r.L),$($r.T) to $($r.R),$($r.B)"
  Check "$tag above another topmost maximised window" ($cover -ne [IntPtr]::Zero -and [W]::Above($bar, $cover))
  Check "$tag clicks go through" ($bar -ne [IntPtr]::Zero -and [W]::WindowFromPoint($pt) -ne $bar)
  Check "$tag does not take focus" ($bar -ne [IntPtr]::Zero -and [W]::GetForegroundWindow() -ne $bar)
  Check "$tag at the top edge" ($bar -ne [IntPtr]::Zero -and $r.T -lt 60)
  Shot "bar-$tag"
} }

# 4. The biggest app is the one that really uses the most.
$hog = Start-Process powershell -PassThru -WindowStyle Hidden -ArgumentList '-Command', '$a = New-Object byte[] 1500MB; for ($i=0; $i -lt $a.Length; $i+=4096) { $a[$i]=1 }; Start-Sleep 60; $a.Length'
Start-Sleep 20
Shot 'bar-hog'
Stop-Process $hog -Force

# 5. What the monitor itself costs.
$p.Refresh(); $t0 = $p.TotalProcessorTime.TotalSeconds; Start-Sleep 20; $p.Refresh()
$cpu = ($p.TotalProcessorTime.TotalSeconds - $t0) / 20 * 100
$priv = (Get-Counter '\Process(CPU-tool)\Working Set - Private').CounterSamples[0].CookedValue / 1MB
"own cost: private working set {0:n1} MB, working set {1:n1} MB, {2:n2}% of one core" -f $priv, ($p.WorkingSet64 / 1MB), $cpu
Check 'uses under 30 MB' ($priv -lt 30)
Stop-Process $p, $form -Force
if ($failed) { throw "$failed checks failed" }
