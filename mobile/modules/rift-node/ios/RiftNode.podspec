Pod::Spec.new do |s|
  s.name           = 'RiftNode'
  s.version        = '0.0.0'
  s.summary        = 'The Rift node embedded in the phone app'
  s.license        = 'MIT'
  s.author         = 'Rift'
  s.homepage       = 'https://github.com/jinglu99/rift'
  s.platforms      = { :ios => '16.4' }
  s.swift_version  = '5.9'
  s.source         = { git: 'https://github.com/jinglu99/rift.git' }
  s.static_framework = true

  s.dependency 'ExpoModulesCore'

  s.source_files = '*.swift'
  # Made by make mobile-native-ios.
  s.vendored_frameworks = 'Frameworks/Riftbind.xcframework'
  s.libraries = 'resolv'
  s.pod_target_xcconfig = { 'DEFINES_MODULE' => 'YES' }
end
