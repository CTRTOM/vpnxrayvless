[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
[Console]::InputEncoding = New-Object Text.UTF8Encoding($false)
$ErrorActionPreference = 'Stop'

# Enable Per-Monitor V2 DPI awareness on Windows 10/11 before creating forms.
try {
    Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class DpiHelper {
    [DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr value);
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
}
'@ -ErrorAction SilentlyContinue
    if (-not [DpiHelper]::SetProcessDpiAwarenessContext([IntPtr](-4))) {
        [void][DpiHelper]::SetProcessDPIAware()
    }
} catch {}

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()

$initLine = [Console]::In.ReadLine()
if (-not $initLine) { exit 0 }
$prefs = $initLine | ConvertFrom-Json

$script:quitting = $false
$script:connected = $false
$script:busy = $false
$script:outLock = New-Object Object

function Send-Cmd($obj) {
    $json = $obj | ConvertTo-Json -Compress -Depth 6
    [System.Threading.Monitor]::Enter($script:outLock)
    try {
        [Console]::Out.WriteLine($json)
        [Console]::Out.Flush()
    } finally {
        [System.Threading.Monitor]::Exit($script:outLock)
    }
}

$appIcon = [Drawing.SystemIcons]::Shield
if ($prefs.exe -and (Test-Path $prefs.exe)) {
    try { $appIcon = [Drawing.Icon]::ExtractAssociatedIcon($prefs.exe) } catch {}
}

$form = New-Object Windows.Forms.Form
$form.Text = 'VPNX'
$form.AutoScaleMode = 'Dpi'
$form.Font = New-Object Drawing.Font('Segoe UI', 9.5)
$form.ClientSize = New-Object Drawing.Size(620, 460)
$form.MinimumSize = New-Object Drawing.Size(580, 440)
$form.StartPosition = 'CenterScreen'
$form.Icon = $appIcon

$tabs = New-Object Windows.Forms.TabControl
$tabs.Dock = 'Fill'
$form.Controls.Add($tabs)

function Page($name) {
    $p = New-Object Windows.Forms.TabPage
    $p.Text = $name
    $p.Padding = New-Object Windows.Forms.Padding(12)
    $tabs.TabPages.Add($p)
    return $p
}

function Control($page, $type, $text, $x, $y, $w, $h) {
    $c = New-Object ("Windows.Forms." + $type)
    $c.Text = $text
    $c.SetBounds($x, $y, $w, $h)
    $page.Controls.Add($c)
    return $c
}

function Pick($filter) {
    $d = New-Object Windows.Forms.OpenFileDialog
    $d.Filter = $filter
    try { if ($d.ShowDialog($form) -eq 'OK') { return $d.FileName } }
    finally { $d.Dispose() }
}

$vpn = Page 'Подключение'
$dpiPage = Page 'Обход DPI'
$install = Page 'Установка на VPS'
$split = Page 'Раздельный туннель'

# --- Tab 1: Connection ---
$null = Control $vpn Label 'Профиль VLESS (необязателен, если включён «Обход DPI»)' 12 12 520 22
$profile = Control $vpn TextBox ([string]$prefs.profile) 12 36 390 26
$profile.ReadOnly = $true
$profile.Anchor = 'Top,Left,Right'
$browse = Control $vpn Button 'Выбрать…' 408 35 90 28
$browse.Anchor = 'Top,Right'
$clearProfile = Control $vpn Button 'Убрать' 504 35 76 28
$clearProfile.Anchor = 'Top,Right'

$connect = Control $vpn Button 'Подключить' 12 76 160 36
$disconnect = Control $vpn Button 'Отключить' 182 76 140 36
$disconnect.Enabled = $false

$statusLabel = Control $vpn Label 'Статус: Отключено' 334 84 250 24
$statusLabel.Anchor = 'Top,Left,Right'

$null = Control $vpn Label 'Журнал' 12 124 200 20
$logBox = Control $vpn TextBox '' 12 146 572 245
$logBox.Multiline = $true
$logBox.ReadOnly = $true
$logBox.ScrollBars = 'Vertical'
$logBox.Anchor = 'Top,Bottom,Left,Right'
$logBox.Font = New-Object Drawing.Font('Consolas', 9)

# --- Tab 2: DPI Bypass (ByeByeDPI-style) ---
$dpiPrefs = $prefs.dpi
$dpiHasPrefs = $null -ne $dpiPrefs -and ($dpiPrefs.enabled -or $dpiPrefs.youtube -or $dpiPrefs.discord -or $dpiPrefs.telegram -or $dpiPrefs.fragLength)
$null = Control $dpiPage Label 'Локальный обход DPI (фрагментация TLS ClientHello + UDP-шум, аналог ByeByeDPI). Работает без VPS или совместно с VPS (разгружая сервер).' 12 10 572 38
$dpiEnabled = Control $dpiPage CheckBox 'Включить обход DPI (работает без VPS)' 12 54 420 24
$dpiEnabled.Checked = if ($null -ne $dpiPrefs) { [bool]$dpiPrefs.enabled } else { $false }
$dpiYoutube = Control $dpiPage CheckBox 'YouTube (видео и превью)' 28 84 250 24
$dpiYoutube.Checked = if ($dpiHasPrefs) { [bool]$dpiPrefs.youtube } else { $true }
$dpiDiscord = Control $dpiPage CheckBox 'Discord (чат и голос)' 28 110 250 24
$dpiDiscord.Checked = if ($dpiHasPrefs) { [bool]$dpiPrefs.discord } else { $true }
$dpiTelegram = Control $dpiPage CheckBox 'Telegram (приложение и веб)' 28 136 250 24
$dpiTelegram.Checked = if ($dpiHasPrefs) { [bool]$dpiPrefs.telegram } else { $true }
$dpiUdpNoise = Control $dpiPage CheckBox 'UDP-шум (для QUIC / голоса Discord)' 28 164 340 24
$dpiUdpNoise.Checked = if ($dpiHasPrefs) { [bool]$dpiPrefs.udpNoise } else { $true }

$null = Control $dpiPage Label 'Длина фрагмента (байт)' 310 86 170 20
$dpiFragLen = Control $dpiPage TextBox $(if ($dpiPrefs -and $dpiPrefs.fragLength) { [string]$dpiPrefs.fragLength } else { '1-3' }) 485 84 95 24
$null = Control $dpiPage Label 'Интервал (мс)' 310 118 170 20
$dpiFragDelay = Control $dpiPage TextBox $(if ($dpiPrefs -and $dpiPrefs.fragDelay) { [string]$dpiPrefs.fragDelay } else { '5-10' }) 485 116 95 24

$null = Control $dpiPage Label 'Доп. домены для обхода DPI (по одному на строку)' 12 200 490 20
$dpiCustom = Control $dpiPage TextBox '' 12 222 572 110
$dpiCustom.Multiline = $true; $dpiCustom.ScrollBars = 'Vertical'; $dpiCustom.Anchor = 'Top,Left,Right'
if ($dpiPrefs -and $dpiPrefs.custom) {
    $dpiCustom.Lines = [string[]]@($dpiPrefs.custom | Where-Object { $_ })
}
$saveDpi = Control $dpiPage Button 'Сохранить' 12 346 140 34

function Sync-DpiControls {
    $on = [bool]$dpiEnabled.Checked
    $dpiYoutube.Enabled = $on; $dpiDiscord.Enabled = $on; $dpiTelegram.Enabled = $on
    $dpiUdpNoise.Enabled = $on; $dpiFragLen.Enabled = $on; $dpiFragDelay.Enabled = $on; $dpiCustom.Enabled = $on
}
$dpiEnabled.Add_CheckedChanged({ Sync-DpiControls })
Sync-DpiControls

# --- Tab 3: Install on VPS ---
$null = Control $install Label 'Debian 12+ / Ubuntu 22.04+ · вход по SSH от root · VLESS REALITY 443/TCP' 12 10 560 22
$null = Control $install Label 'IPv4 сервера' 12 42 225 20
$ip = Control $install TextBox '' 12 64 280 26
$null = Control $install Label 'Порт SSH' 308 42 120 20
$port = Control $install TextBox '22' 308 64 95 26
$null = Control $install Label 'Пароль root или парольная фраза ключа' 12 100 490 20
$password = Control $install TextBox '' 12 122 450 26
$password.UseSystemPasswordChar = $true
$null = Control $install Label 'SNI маскировки REALITY (необязательно, по умолчанию www.samsung.com)' 12 158 560 20
$sni = Control $install TextBox '' 12 180 450 26
$null = Control $install Label 'Приватный SSH-ключ (если вход по ключу)' 12 216 505 20
$key = Control $install TextBox '' 12 238 450 26
$pickKey = Control $install Button 'Выбрать…' 472 237 104 28
$pickKey.Add_Click({ $path = Pick 'SSH key|*.*'; if ($path) { $key.Text = $path } })
$deploy = Control $install Button 'Установить на VPS' 12 282 195 36

# --- Tab 4: Split Tunnel ---
$null = Control $split Label 'Через VPS идут выбранные приложения и указанные сайты во всех приложениях. Оба списка пусты — весь трафик через VPS.' 12 8 572 38
$null = Control $split Label 'Приложения (.exe), по одному на строку' 12 52 492 20
$apps = Control $split TextBox '' 12 74 452 76
$apps.Multiline = $true; $apps.ScrollBars = 'Vertical'; $apps.Anchor = 'Top,Left,Right'
$apps.Lines = [string[]]@($prefs.apps | Where-Object { $_ })
$pickApp = Control $split Button 'Добавить…' 472 74 104 28
$pickApp.Anchor = 'Top,Right'
$pickApp.Add_Click({
    $path = Pick 'Программы (*.exe)|*.exe'
    if ($path) { $apps.Lines = [string[]]@(@($apps.Lines | Where-Object { $_ }) + $path | Select-Object -Unique) }
})
$null = Control $split Label 'Домены с поддоменами, по одному на строку' 12 160 490 20
$sites = Control $split TextBox '' 12 182 572 82
$sites.Multiline = $true; $sites.ScrollBars = 'Vertical'; $sites.Anchor = 'Top,Left,Right'
$sites.Lines = [string[]]@($prefs.sites | Where-Object { $_ })
$noIpv6 = Control $split CheckBox 'Отключить IPv6 в туннеле (если на VPS нет IPv6)' 12 274 480 24
$noIpv6.Checked = [bool]$prefs.disableIpv6
$save = Control $split Button 'Сохранить' 12 310 140 34

function Get-DpiState {
    return @{
        enabled    = [bool]$dpiEnabled.Checked
        youtube    = [bool]$dpiYoutube.Checked
        discord    = [bool]$dpiDiscord.Checked
        telegram   = [bool]$dpiTelegram.Checked
        udpNoise   = [bool]$dpiUdpNoise.Checked
        fragLength = $dpiFragLen.Text.Trim()
        fragDelay  = $dpiFragDelay.Text.Trim()
        custom     = @($dpiCustom.Lines)
    }
}

function Send-Save {
    Send-Cmd @{
        action      = 'save'
        profile     = $profile.Text
        apps        = @($apps.Lines)
        sites       = @($sites.Lines)
        disableIpv6 = [bool]$noIpv6.Checked
        dpi         = (Get-DpiState)
    }
}

$browse.Add_Click({
    $path = Pick 'VPNX (*.vless)|*.vless'
    if ($path) { $profile.Text = $path; Send-Save }
})
$clearProfile.Add_Click({
    $profile.Text = ''
    Send-Save
})

# --- System Tray ---
$trayMenu = New-Object Windows.Forms.ContextMenuStrip
$trayOpen = $trayMenu.Items.Add('Открыть VPNX')
$trayToggle = $trayMenu.Items.Add('Подключить')
$null = $trayMenu.Items.Add('-')
$trayExit = $trayMenu.Items.Add('Выход')

$tray = New-Object Windows.Forms.NotifyIcon
$tray.Icon = $appIcon
$tray.Text = 'VPNX — Отключено'
$tray.ContextMenuStrip = $trayMenu
$tray.Visible = $true

function Show-MainWindow {
    $form.Show()
    $form.WindowState = 'Normal'
    $form.Activate()
}

$trayOpen.Add_Click({ Show-MainWindow })
$tray.Add_DoubleClick({ Show-MainWindow })

function Update-Buttons {
    $connect.Enabled = (-not $script:connected) -and (-not $script:busy)
    $disconnect.Enabled = $script:connected
    $deploy.Enabled = (-not $script:connected) -and (-not $script:busy)
    $save.Enabled = (-not $script:connected) -and (-not $script:busy)
    $saveDpi.Enabled = (-not $script:connected) -and (-not $script:busy)
    $browse.Enabled = (-not $script:connected) -and (-not $script:busy)
    $clearProfile.Enabled = (-not $script:connected) -and (-not $script:busy)
    $trayToggle.Text = if ($script:connected) { 'Отключить' } else { 'Подключить' }
    $trayToggle.Enabled = -not $script:busy
}

function Do-Connect {
    if (-not $profile.Text -and -not $dpiEnabled.Checked) {
        [Windows.Forms.MessageBox]::Show($form, 'Выберите профиль .vless, установите VPN на VPS или включите «Обход DPI».', 'VPNX') | Out-Null
        return
    }
    $script:busy = $true
    Update-Buttons
    Send-Cmd @{
        action      = 'connect'
        profile     = $profile.Text
        apps        = @($apps.Lines)
        sites       = @($sites.Lines)
        disableIpv6 = [bool]$noIpv6.Checked
        dpi         = (Get-DpiState)
    }
}

function Do-Disconnect {
    Send-Cmd @{ action = 'disconnect' }
}

$connect.Add_Click({ Do-Connect })
$disconnect.Add_Click({ Do-Disconnect })
$trayToggle.Add_Click({
    if ($script:connected) { Do-Disconnect } else { Do-Connect }
})

$deploy.Add_Click({
    $script:busy = $true
    Update-Buttons
    $tabs.SelectedTab = $vpn
    Send-Cmd @{
        action      = 'install'
        profile     = $profile.Text
        apps        = @($apps.Lines)
        sites       = @($sites.Lines)
        disableIpv6 = [bool]$noIpv6.Checked
        dpi         = (Get-DpiState)
        ip          = $ip.Text.Trim()
        port        = $port.Text.Trim()
        password    = $password.Text
        key         = $key.Text
        sni         = $sni.Text.Trim()
    }
})

$save.Add_Click({ Send-Save })
$saveDpi.Add_Click({ Send-Save })

$trayExit.Add_Click({
    $script:quitting = $true
    Send-Cmd @{ action = 'quit' }
    $form.Close()
})

$form.Add_FormClosing({
    param($s, $e)
    if (-not $script:quitting -and $script:connected -and $e.CloseReason -eq 'UserClosing') {
        $e.Cancel = $true
        $form.Hide()
        $tray.ShowBalloonTip(2000, 'VPNX', 'Туннель продолжает работать в области уведомлений.', 'Info')
        return
    }
    Send-Cmd @{ action = 'quit' }
})

# Poll backend events from stdin on a background thread.
$readerTask = [System.Threading.Tasks.Task]::Run([Action]{
    try {
        while ($true) {
            $line = [Console]::In.ReadLine()
            if ($null -eq $line) { break }
            if ([string]::IsNullOrWhiteSpace($line)) { continue }
            $ev = $line | ConvertFrom-Json
            if (-not $form.IsDisposed -and $form.IsHandleCreated) {
                $form.BeginInvoke([Action[object]]{
                    param($e)
                    switch ($e.type) {
                        'status' {
                            $script:connected = [bool]$e.connected
                            $script:busy = [bool]$e.busy
                            $statusLabel.Text = 'Статус: ' + $e.text
                            $tip = 'VPNX — ' + $e.text
                            if ($tip.Length -gt 63) { $tip = $tip.Substring(0, 63) }
                            $tray.Text = $tip
                            Update-Buttons
                        }
                        'log' {
                            $logBox.AppendText($e.text + "`r`n")
                        }
                        'profile' {
                            $profile.Text = $e.text
                        }
                        'error' {
                            $script:busy = $false
                            Update-Buttons
                            [Windows.Forms.MessageBox]::Show($form, $e.text, $e.title, 'OK', 'Error') | Out-Null
                        }
                        'info' {
                            [Windows.Forms.MessageBox]::Show($form, $e.text, $e.title, 'OK', 'Information') | Out-Null
                        }
                    }
                }, @($ev)) | Out-Null
            }
        }
    } catch {}
    if (-not $form.IsDisposed -and $form.IsHandleCreated) {
        try {
            $form.BeginInvoke([Action]{ $script:quitting = $true; $form.Close() }) | Out-Null
        } catch {}
    }
})

Update-Buttons
[Windows.Forms.Application]::Run($form)
$tray.Visible = $false
$tray.Dispose()
$form.Dispose()
