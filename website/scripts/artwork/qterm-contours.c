// Original Qterm website documentation background. No third-party image assets.
#include <CoreGraphics/CoreGraphics.h>
#include <ImageIO/ImageIO.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdio.h>
#include <string.h>
int main(int argc,char **argv){
 if(argc!=2)return 1;
 CGColorSpaceRef cs=CGColorSpaceCreateDeviceRGB();
 CGContextRef c=CGBitmapContextCreate(NULL,1800,1100,8,0,cs,kCGImageAlphaPremultipliedLast);
 CGFloat colors[]={.025,.04,.10,1,.12,.10,.24,1,.03,.13,.19,1}, stops[]={0,.55,1};
 CGGradientRef g=CGGradientCreateWithColorComponents(cs,colors,stops,3);
 CGContextDrawLinearGradient(c,g,CGPointMake(0,0),CGPointMake(1800,1100),0);
 CGContextSetRGBStrokeColor(c,.51,.55,.8,.13);CGContextSetLineWidth(c,1.4);
 for(int n=0;n<22;n++){CGFloat y=n*52-120;CGContextMoveToPoint(c,-100,y);CGContextAddCurveToPoint(c,400,y+480,1250,y-200,1900,y+300);CGContextStrokePath(c);}
 CGImageRef img=CGBitmapContextCreateImage(c);
 CFURLRef url=CFURLCreateFromFileSystemRepresentation(NULL,(const UInt8*)argv[1],strlen(argv[1]),false);
 CGImageDestinationRef d=CGImageDestinationCreateWithURL(url,CFSTR("public.png"),1,NULL);CGImageDestinationAddImage(d,img,NULL);return CGImageDestinationFinalize(d)?0:2;
}
