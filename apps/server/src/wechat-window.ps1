$ErrorActionPreference = 'Stop'
$session = (Get-Process -Id $PID).SessionId
$clients = @(Get-Process -Name Weixin,WeChat -ErrorAction SilentlyContinue |
    Where-Object { $_.SessionId -eq $session })
if (!$clients.Count) {
    'NOT_RUNNING'
    exit 0
}

try {
    Add-Type -AssemblyName UIAutomationClient
    $windows = @(foreach ($client in $clients) {
        if ($client.MainWindowHandle -eq 0 -or $client.Path -ne $env:WEBRIDGE_CLIENT) { continue }
        $window = [System.Windows.Automation.AutomationElement]::FromHandle($client.MainWindowHandle)
        if ($window.Current.ProcessId -eq $client.Id -and
            $window.Current.ClassName -in 'mmui::LoginWindow','mmui::MainWindow','WeChatLoginWndForPC','WeChatMainWndForPC') {
            $window
        }
    })
    if ($windows.Count -gt 1) { 'MULTIPLE_WINDOWS' }
    elseif (!$windows.Count) { 'UNKNOWN' }
    elseif ($windows[0].Current.ClassName -in 'mmui::MainWindow','WeChatMainWndForPC') {
        # Never inspect chat controls or infer account identity from a main window.
        'MAIN_WINDOW'
    }
    elseif ($env:WEBRIDGE_MODE -eq 'launch') {
        $pattern = $null
        if ($windows[0].TryGetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern, [ref]$pattern) -and
            $pattern.Current.WindowVisualState -eq [System.Windows.Automation.WindowVisualState]::Minimized) {
            $pattern.SetWindowVisualState([System.Windows.Automation.WindowVisualState]::Normal)
        }
        $windows[0].SetFocus()
        'LOGIN_WINDOW'
    }
    else {
        $controls = $windows[0].FindAll(
            [System.Windows.Automation.TreeScope]::Descendants,
            [System.Windows.Automation.Condition]::TrueCondition
        )
        $state = 'LOGIN_WINDOW'
        $hasImage = $false
        $scanLabel = $false
        foreach ($control in $controls) {
            $item = $control.Current
            if ($item.IsOffscreen) { continue }
            if ($item.ClassName -eq 'mmui::XImageView' -and $item.Name -eq '二维码') { $hasImage = $true }
            if ($item.ClassName -eq 'mmui::XTextView' -and $item.Name -eq '扫码登录') { $scanLabel = $true }
            if ($item.Name -in '二维码已失效','二维码已过期','刷新二维码','点击刷新二维码') {
                $state = 'EXPIRED'
                break
            }
            if ($item.Name -in '请在手机上确认登录','请在手机微信上确认登录','请在手机上点击确认登录') {
                $state = 'WAITING_PHONE_CONFIRMATION'
                break
            }
            if ($item.Name -in '请使用微信扫描二维码登录','使用微信扫一扫登录','请用微信扫码登录','登录二维码') {
                $state = 'QR_READY'
            }
            elseif ($state -eq 'LOGIN_WINDOW' -and $item.Name -in '切换账号','切换帐号') {
                $state = 'ACCOUNT_PICKER'
            }
        }
        if ($state -eq 'LOGIN_WINDOW' -and $hasImage -and $scanLabel) { 'QR_READY' }
        else { $state }
    }
} catch {
    # Windows can disappear during login. A missing window is never evidence of success.
    'UNKNOWN'
}
exit 0
