# Vane 2.0 R8 rules (release & devRelease).
#
# gomobile bind: libgojni.so resolves Java classes, methods and fields by name over JNI
# (FindClass / GetMethodID) in both directions, so the generated bindings and the Seq
# runtime must survive R8 unrenamed and unshrunk.
-keep class go.** { *; }
-keep class dev.vane.core.** { *; }
-keep class * implements dev.vane.core.vane.PlatformBridge { *; }

# AIDL Binder contracts shared between MainActivity and the :vpn process.
-keep class dev.vane.vpn.IVane* { *; }
-keep class dev.vane.vpn.IVane*$* { *; }
-keepclassmembers class * {
    @android.webkit.JavascriptInterface <methods>;
}

-keepattributes Signature,InnerClasses,EnclosingMethod,*Annotation*
-keepclasseswithmembernames,includedescriptorclasses class * {
    native <methods>;
}
