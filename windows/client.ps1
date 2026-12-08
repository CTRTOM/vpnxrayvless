[Console]::OutputEncoding = New-Object Text.UTF8Encoding($false)
[Console]::InputEncoding = New-Object Text.UTF8Encoding($false)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()
$prefs = [Console]::In.ReadToEnd() | ConvertFrom-Json
$form = New-Object Windows.Forms.Form
$form.Text = 'VPNX'
$form.ClientSize = New-Object Drawing.Size(550,360)
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.StartPosition = 'CenterScreen'
$tabs = New-Object Windows.Forms.TabControl
$tabs.Dock = 'Fill'
$form.Controls.Add($tabs)
function Page($name) {
    $p = New-Object Windows.Forms.TabPage
    $p.Text = $name
    $tabs.TabPages.Add($p)
    return $p
}
function Control($page,$type,$text,$x,$y,$w,$h) {
    $c = New-Object ("Windows.Forms."+$type)
    $c.Text = $text
    $c.SetBounds($x,$y,$w,$h)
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
$install = Page 'Установка на VPS'
$split = Page 'Раздельный туннель'
$null = Control $vpn Label 'Профиль VLESS' 16 24 400 22
$profile = Control $vpn TextBox ([string]$prefs.profile) 16 52 390 25
$profile.ReadOnly = $true
$browse = Control $vpn Button 'Выбрать…' 413 50 108 28
$browse.Add_Click({ $path = Pick 'VPNX (*.vless)|*.vless'; if ($path) { $profile.Text=$path } })
$connect = Control $vpn Button 'Подключить' 16 105 170 36
$connect.Add_Click({
    if (!$profile.Text) { [Windows.Forms.MessageBox]::Show('Выберите профиль или установите VPN на VPS.'); return }
    $form.Tag='connect'; $form.Close()
})
$null = Control $install Label 'Debian 12 · вход по SSH от имени root · порт VPN 443/TCP' 16 14 505 25
$null = Control $install Label 'IPv4 сервера' 16 52 225 20
$ip = Control $install TextBox '' 16 76 270 26
$null = Control $install Label 'Порт SSH' 306 52 170 20
$port = Control $install TextBox '22' 306 76 95 26
$null = Control $install Label 'Пароль root или парольная фраза ключа' 16 114 490 20
$password = Control $install TextBox '' 16 137 390 26
$password.UseSystemPasswordChar = $true
$null = Control $install Label 'Приватный SSH-ключ (если вход по ключу)' 16 178 505 22
$key = Control $install TextBox '' 16 202 390 25
$pickKey = Control $install Button 'Выбрать…' 413 200 108 28
$pickKey.Add_Click({ $path=Pick 'SSH key|*.*'; if ($path) { $key.Text=$path } })
$deploy = Control $install Button 'Установить на VPS' 16 258 190 36
$deploy.Add_Click({ $form.Tag='install'; $form.Close() })

$null = Control $split Label 'Через VPN идут выбранные приложения и указанные сайты во всех приложениях. Оба списка пусты — весь трафик через VPN.' 16 10 508 42
$null = Control $split Label 'Приложения (.exe), по одному на строку' 16 59 492 20
$apps = Control $split TextBox '' 16 80 389 72
$apps.Multiline=$true; $apps.ScrollBars='Vertical'; $apps.Lines=[string[]]@($prefs.apps | Where-Object { $_ })
$pickApp = Control $split Button 'Добавить…' 413 80 108 28
$pickApp.Add_Click({ $path=Pick 'Программы (*.exe)|*.exe'; if ($path) { $apps.Lines=[string[]]@(@($apps.Lines | Where-Object { $_ }) + $path | Select-Object -Unique) } })
$null = Control $split Label 'Домены с поддоменами, по одному на строку' 16 165 490 22
$sites = Control $split TextBox '' 16 188 505 76
$sites.Multiline=$true; $sites.ScrollBars='Vertical'; $sites.Lines=[string[]]@($prefs.sites | Where-Object { $_ })
$save = Control $split Button 'Сохранить' 16 276 140 32
$save.Add_Click({ $form.Tag='save'; $form.Close() })
$null=$form.ShowDialog()
if ($form.Tag) {
    $result=@{action=$form.Tag;profile=$profile.Text;apps=@($apps.Lines);sites=@($sites.Lines)}
    if ($form.Tag -eq 'install') {
        $result.ip=$ip.Text.Trim();$result.port=$port.Text.Trim()
        $result.password=$password.Text;$result.key=$key.Text
    }
    [Console]::Write(($result | ConvertTo-Json -Compress))
}
$form.Dispose()
